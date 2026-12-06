//! Rust PDK for Veylo plugins.
//!
//! The ABI is the same handle-based JSON protocol the Go PDK speaks
//! (`sdk/api`): the host allocates buffers in plugin memory through
//! `veylo_alloc`, reads them through `veylo_data`, and calls one dispatcher,
//! `veylo_invoke`. Host functions are imports from module `veylo_v1`.
//!
//! A plugin defines one handler and exports the ABI with the macro:
//!
//! ```ignore
//! fn handle(fn_name: &str, args: &[u8]) -> Result<Vec<u8>, String> {
//!     match fn_name {
//!         "tool_call" => Ok(veylo_pdk::tool_text_result("hi")),
//!         _ => Err("not implemented".into()),
//!     }
//! }
//!
//! veylo_pdk::export_plugin!(handle);
//! ```
//!
//! Build with `cargo build --release --target wasm32-wasip1` and put the
//! resulting `.wasm` in the plugin package as `main`.
#![allow(clippy::missing_safety_doc)]

use std::sync::Mutex;

/// ABI version the host implements.
pub const ABI_VERSION: u32 = 1;

/// Host function names, as the imports are exported by the host.
pub const HOST_LOG: &str = "log";
pub const HOST_KV_GET: &str = "kv_get";
pub const HOST_KV_SET: &str = "kv_set";
pub const HOST_KV_DELETE: &str = "kv_delete";
pub const HOST_KV_LIST: &str = "kv_list";
pub const HOST_SECRET_GET: &str = "secret_get";
pub const HOST_FS_READ: &str = "fs_read";
pub const HOST_FS_WRITE: &str = "fs_write";
pub const HOST_HTTP_FETCH: &str = "http_fetch";
pub const HOST_SESSIONS_LIST: &str = "sessions_list";
pub const HOST_SESSIONS_GET: &str = "sessions_get";
pub const HOST_SESSIONS_SEND: &str = "sessions_send";
pub const HOST_NOTIFY: &str = "notify";
pub const HOST_PANEL_INVALIDATE: &str = "panel_invalidate";
pub const HOST_EMIT: &str = "emit";

/// Invoke function names a handler sees.
pub const FN_ACTIVATE: &str = "activate";
pub const FN_DEACTIVATE: &str = "deactivate";
pub const FN_TOOL_PLAN: &str = "tool_plan";
pub const FN_TOOL_CALL: &str = "tool_call";
pub const FN_COMMAND_RUN: &str = "command_run";
pub const FN_HOOK: &str = "hook";
pub const FN_PANEL_RENDER: &str = "panel_render";
pub const FN_PANEL_ACTION: &str = "panel_action";
pub const FN_EVENT: &str = "event";

/// The buffer host functions write their result into.
const HOST_RESULT_CAP: usize = 1 << 20;

/// Handle table. Handles, not pointers, because a pointer into a moved or
/// collected `Vec` would not keep the bytes alive.
static HANDLES: Mutex<Option<Vec<Vec<u8>>>> = Mutex::new(None);

/// The fixed host-result buffer.
static HOST_RESULT: Mutex<Option<Vec<u8>>> = Mutex::new(None);

fn handles<T>(f: impl FnOnce(&mut Vec<Vec<u8>>) -> T) -> T {
    let mut guard = HANDLES.lock().expect("handle table poisoned");
    let table = guard.get_or_insert_with(Vec::new);
    f(table)
}

fn host_result<T>(f: impl FnOnce(&mut Vec<u8>) -> T) -> T {
    let mut guard = HOST_RESULT.lock().expect("host result poisoned");
    let buf = guard.get_or_insert_with(|| vec![0u8; HOST_RESULT_CAP]);
    f(buf)
}

/// pack joins two 32-bit values the way the ABI expects.
fn pack(hi: u32, lo: u32) -> u64 {
    ((hi as u64) << 32) | (lo as u64)
}

/// unpack splits one.
fn unpack(v: u64) -> (u32, u32) {
    ((v >> 32) as u32, v as u32)
}

/// allocates a buffer and returns its handle.
pub fn alloc(n: u32) -> u32 {
    handles(|table| {
        table.push(vec![0u8; n as usize]);
        table.len() as u32
    })
}

/// free releases a handle.
pub fn free(handle: u32) {
    handles(|table| {
        if handle >= 1 && (handle as usize) <= table.len() {
            table[(handle as usize) - 1] = Vec::new();
        }
    })
}

/// data returns (ptr << 32) | len for a handle.
pub fn data(handle: u32) -> u64 {
    if handle == 0 {
        return 0;
    }
    handles(|table| {
        let index = handle as usize - 1;
        if index >= table.len() || table[index].is_empty() {
            return 0;
        }
        let buffer = &table[index];
        pack(buffer.as_ptr() as u32, buffer.len() as u32)
    })
}

/// host_result_ptr returns the host-result buffer's address and capacity.
pub fn host_result_ptr() -> u64 {
    host_result(|buffer| pack(buffer.as_ptr() as u32, buffer.len() as u32))
}

/// init prepares the buffers. It runs once per instance.
pub fn init() -> u64 {
    host_result(|_| 0);
    handles(|_| 0);
    0
}

/// invoke dispatches one ABI function through the plugin's handler and returns
/// (status << 32) | result handle.
pub fn invoke(fn_handle: u32, args_handle: u32, handler: fn(&str, &[u8]) -> Result<Vec<u8>, String>) -> u64 {
    let name = read_handle(fn_handle).unwrap_or_default();
    let args = read_handle(args_handle).unwrap_or_default();
    let fn_name = String::from_utf8_lossy(&name).to_string();
    match handler(&fn_name, &args) {
        Ok(result) => pack(0, alloc_bytes(result)),
        Err(message) => pack(1, alloc_bytes(error_body(&message))),
    }
}

/// read_handle copies a handle's bytes.
fn read_handle(handle: u32) -> Option<Vec<u8>> {
    if handle == 0 {
        return Some(Vec::new());
    }
    handles(|table| {
        let index = handle as usize - 1;
        table.get(index).cloned()
    })
}

/// alloc_bytes stores bytes and returns the handle.
fn alloc_bytes(bytes: Vec<u8>) -> u32 {
    handles(|table| {
        table.push(bytes);
        table.len() as u32
    })
}

/// error_body builds the ABI's error JSON.
fn error_body(message: &str) -> Vec<u8> {
    format!("{{\"error\":{}}}", json_string(message)).into_bytes()
}

/// host_call calls one host function with a JSON request and returns its JSON
/// result. The host checks permissions and answers with an error body when it
/// refuses.
pub fn host_call(name: &str, request: &[u8]) -> Result<Vec<u8>, String> {
    #[cfg(target_arch = "wasm32")]
    {
        let (status, len) = unpack(call_import(name, request)?);
        let bytes = host_result(|buffer| {
            let len = (len as usize).min(buffer.len());
            buffer[..len].to_vec()
        });
        match status {
            0 => Ok(bytes),
            1 => Err(error_text(&bytes)),
            2 => Err(format!("{name}: result exceeds the host buffer")),
            other => Err(format!("{name}: host status {other}")),
        }
    }
    #[cfg(not(target_arch = "wasm32"))]
    {
        let _ = (name, request);
        Err("host functions are only available in a wasm plugin".into())
    }
}

/// error_text extracts the message of an error body.
fn error_text(body: &[u8]) -> String {
    string_field(body, "error").unwrap_or_else(|| String::from_utf8_lossy(body).to_string())
}

// ── host imports ─────────────────────────────────────────────────────────

#[cfg(target_arch = "wasm32")]
#[link(wasm_import_module = "veylo_v1")]
extern "C" {
    #[link_name = "log"]
    fn ext_log(ptr: *const u8, len: u32) -> u64;
    #[link_name = "kv_get"]
    fn ext_kv_get(ptr: *const u8, len: u32) -> u64;
    #[link_name = "kv_set"]
    fn ext_kv_set(ptr: *const u8, len: u32) -> u64;
    #[link_name = "kv_delete"]
    fn ext_kv_delete(ptr: *const u8, len: u32) -> u64;
    #[link_name = "kv_list"]
    fn ext_kv_list(ptr: *const u8, len: u32) -> u64;
    #[link_name = "secret_get"]
    fn ext_secret_get(ptr: *const u8, len: u32) -> u64;
    #[link_name = "fs_read"]
    fn ext_fs_read(ptr: *const u8, len: u32) -> u64;
    #[link_name = "fs_write"]
    fn ext_fs_write(ptr: *const u8, len: u32) -> u64;
    #[link_name = "http_fetch"]
    fn ext_http_fetch(ptr: *const u8, len: u32) -> u64;
    #[link_name = "sessions_list"]
    fn ext_sessions_list(ptr: *const u8, len: u32) -> u64;
    #[link_name = "sessions_get"]
    fn ext_sessions_get(ptr: *const u8, len: u32) -> u64;
    #[link_name = "sessions_send"]
    fn ext_sessions_send(ptr: *const u8, len: u32) -> u64;
    #[link_name = "notify"]
    fn ext_notify(ptr: *const u8, len: u32) -> u64;
    #[link_name = "panel_invalidate"]
    fn ext_panel_invalidate(ptr: *const u8, len: u32) -> u64;
    #[link_name = "emit"]
    fn ext_emit(ptr: *const u8, len: u32) -> u64;
}

/// call_import routes one host function call.
#[cfg(target_arch = "wasm32")]
fn call_import(name: &str, request: &[u8]) -> Result<u64, String> {
    let function = match name {
        HOST_LOG => ext_log,
        HOST_KV_GET => ext_kv_get,
        HOST_KV_SET => ext_kv_set,
        HOST_KV_DELETE => ext_kv_delete,
        HOST_KV_LIST => ext_kv_list,
        HOST_SECRET_GET => ext_secret_get,
        HOST_FS_READ => ext_fs_read,
        HOST_FS_WRITE => ext_fs_write,
        HOST_HTTP_FETCH => ext_http_fetch,
        HOST_SESSIONS_LIST => ext_sessions_list,
        HOST_SESSIONS_GET => ext_sessions_get,
        HOST_SESSIONS_SEND => ext_sessions_send,
        HOST_NOTIFY => ext_notify,
        HOST_PANEL_INVALIDATE => ext_panel_invalidate,
        HOST_EMIT => ext_emit,
        other => return Err(format!("unknown host function {other}")),
    };
    let ptr = if request.is_empty() { std::ptr::null() } else { request.as_ptr() };
    Ok(unsafe { function(ptr, request.len() as u32) })
}

// ── ergonomics ───────────────────────────────────────────────────────────

/// Log writes one line to the host log.
pub fn log(level: &str, message: &str) {
    let body = format!(
        "{{\"level\":{},\"message\":{}}}",
        json_string(level),
        json_string(message)
    );
    let _ = host_call(HOST_LOG, body.as_bytes());
}

/// tool_text_result builds a `ToolCallResult` carrying one text part.
pub fn tool_text_result(text: &str) -> Vec<u8> {
    format!("{{\"text\":{}}}", json_string(text)).into_bytes()
}

/// tool_error_result builds an error `ToolCallResult`.
pub fn tool_error_result(text: &str) -> Vec<u8> {
    format!(
        "{{\"text\":{},\"is_error\":true}}",
        json_string(text)
    )
    .into_bytes()
}

/// tool_plan_result builds a plan with the given effects and one host target.
pub fn tool_plan_result(effects: &[&str], host: Option<&str>) -> Vec<u8> {
    let effects: Vec<String> = effects.iter().map(|e| json_string(e)).collect();
    let targets = match host {
        Some(host) => format!(
            "[{{\"kind\":\"host\",\"value\":{}}}]",
            json_string(host)
        ),
        None => "[]".to_string(),
    };
    format!(
        "{{\"effects\":[{}],\"targets\":{}}}",
        effects.join(","),
        targets
    )
    .into_bytes()
}

/// string_field reads a top-level string field from a JSON object. It is a
/// small scanner, not a full parser: plugins that need more should bring their
/// own JSON crate.
pub fn string_field(json: &[u8], key: &str) -> Option<String> {
    let text = String::from_utf8_lossy(json);
    let needle = format!("\"{key}\"");
    let start = text.find(&needle)? + needle.len();
    let mut rest = text[start..].chars().peekable();
    while let Some(c) = rest.next() {
        if c == ':' {
            break;
        }
    }
    while matches!(rest.peek(), Some(c) if c.is_whitespace()) {
        rest.next();
    }
    if rest.peek() != Some(&'"') {
        return None;
    }
    rest.next();
    let mut out = String::new();
    while let Some(c) = rest.next() {
        match c {
            '"' => return Some(out),
            '\\' => match rest.next() {
                Some('n') => out.push('\n'),
                Some('t') => out.push('\t'),
                Some('r') => out.push('\r'),
                Some('"') => out.push('"'),
                Some('\\') => out.push('\\'),
                Some(other) => out.push(other),
                None => return None,
            },
            other => out.push(other),
        }
    }
    None
}

/// json_string quotes a string for JSON output.
pub fn json_string(value: &str) -> String {
    let mut out = String::with_capacity(value.len() + 2);
    out.push('"');
    for c in value.chars() {
        match c {
            '"' => out.push_str("\\\""),
            '\\' => out.push_str("\\\\"),
            '\n' => out.push_str("\\n"),
            '\r' => out.push_str("\\r"),
            '\t' => out.push_str("\\t"),
            c if (c as u32) < 0x20 => out.push_str(&format!("\\u{:04x}", c as u32)),
            c => out.push(c),
        }
    }
    out.push('"');
    out
}

/// export_plugin defines the ABI exports around a handler. The handler sees the
/// invoke function name (`tool_call`, `command_run`, …) and the raw arguments,
/// and returns the raw result or an error message.
#[macro_export]
macro_rules! export_plugin {
    ($handler:path) => {
        #[no_mangle]
        pub extern "C" fn veylo_abi() -> u32 {
            $crate::ABI_VERSION
        }

        #[no_mangle]
        pub extern "C" fn veylo_init() -> u64 {
            $crate::init()
        }

        #[no_mangle]
        pub extern "C" fn veylo_alloc(n: u32) -> u32 {
            $crate::alloc(n)
        }

        #[no_mangle]
        pub extern "C" fn veylo_free(handle: u32) {
            $crate::free(handle)
        }

        #[no_mangle]
        pub extern "C" fn veylo_data(handle: u32) -> u64 {
            $crate::data(handle)
        }

        #[no_mangle]
        pub extern "C" fn veylo_host_result() -> u64 {
            $crate::host_result_ptr()
        }

        #[no_mangle]
        pub extern "C" fn veylo_invoke(fn_handle: u32, args_handle: u32) -> u64 {
            $crate::invoke(fn_handle, args_handle, $handler)
        }
    };
}
