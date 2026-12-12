#![allow(clippy::missing_safety_doc)]

use std::sync::Mutex;

pub const ABI_VERSION: u32 = 1;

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

pub const FN_ACTIVATE: &str = "activate";
pub const FN_DEACTIVATE: &str = "deactivate";
pub const FN_TOOL_PLAN: &str = "tool_plan";
pub const FN_TOOL_CALL: &str = "tool_call";
pub const FN_COMMAND_RUN: &str = "command_run";
pub const FN_HOOK: &str = "hook";
pub const FN_PANEL_RENDER: &str = "panel_render";
pub const FN_PANEL_ACTION: &str = "panel_action";
pub const FN_EVENT: &str = "event";

const HOST_RESULT_CAP: usize = 1 << 20;

// Handles, not pointers: a pointer into a moved or collected Vec would not
// keep the bytes alive.
static HANDLES: Mutex<Option<Vec<Vec<u8>>>> = Mutex::new(None);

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

fn pack(hi: u32, lo: u32) -> u64 {
    ((hi as u64) << 32) | (lo as u64)
}

fn unpack(v: u64) -> (u32, u32) {
    ((v >> 32) as u32, v as u32)
}

pub fn alloc(n: u32) -> u32 {
    handles(|table| {
        table.push(vec![0u8; n as usize]);
        table.len() as u32
    })
}

pub fn free(handle: u32) {
    handles(|table| {
        if handle >= 1 && (handle as usize) <= table.len() {
            table[(handle as usize) - 1] = Vec::new();
        }
    })
}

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

pub fn host_result_ptr() -> u64 {
    host_result(|buffer| pack(buffer.as_ptr() as u32, buffer.len() as u32))
}

pub fn init() -> u64 {
    host_result(|_| 0);
    handles(|_| 0);
    0
}

pub fn invoke(fn_handle: u32, args_handle: u32, handler: fn(&str, &[u8]) -> Result<Vec<u8>, String>) -> u64 {
    let name = read_handle(fn_handle).unwrap_or_default();
    let args = read_handle(args_handle).unwrap_or_default();
    let fn_name = String::from_utf8_lossy(&name).to_string();
    match handler(&fn_name, &args) {
        Ok(result) => pack(0, alloc_bytes(result)),
        Err(message) => pack(1, alloc_bytes(error_body(&message))),
    }
}

fn read_handle(handle: u32) -> Option<Vec<u8>> {
    if handle == 0 {
        return Some(Vec::new());
    }
    handles(|table| {
        let index = handle as usize - 1;
        table.get(index).cloned()
    })
}

fn alloc_bytes(bytes: Vec<u8>) -> u32 {
    handles(|table| {
        table.push(bytes);
        table.len() as u32
    })
}

fn error_body(message: &str) -> Vec<u8> {
    format!("{{\"error\":{}}}", json_string(message)).into_bytes()
}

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

fn error_text(body: &[u8]) -> String {
    string_field(body, "error").unwrap_or_else(|| String::from_utf8_lossy(body).to_string())
}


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


pub fn log(level: &str, message: &str) {
    let body = format!(
        "{{\"level\":{},\"message\":{}}}",
        json_string(level),
        json_string(message)
    );
    let _ = host_call(HOST_LOG, body.as_bytes());
}

pub fn tool_text_result(text: &str) -> Vec<u8> {
    format!("{{\"text\":{}}}", json_string(text)).into_bytes()
}

pub fn tool_error_result(text: &str) -> Vec<u8> {
    format!(
        "{{\"text\":{},\"is_error\":true}}",
        json_string(text)
    )
    .into_bytes()
}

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
