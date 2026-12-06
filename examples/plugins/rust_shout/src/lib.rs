//! A Rust Veylo plugin: one tool that shouts, one command, and a key-value
//! store round trip, so the PDK's host functions are exercised too.

use veylo_pdk as pdk;

fn handle(fn_name: &str, args: &[u8]) -> Result<Vec<u8>, String> {
    match fn_name {
        pdk::FN_ACTIVATE => {
            pdk::log("info", "rust_shout activated");
            Ok(b"{}".to_vec())
        }
        pdk::FN_TOOL_CALL => {
            let tool = pdk::string_field(args, "name").unwrap_or_default();
            match tool.as_str() {
                "shout" => {
                    let text = pdk::string_field(args, "text").unwrap_or_else(|| "hello".into());
                    // The key-value store is the plugin's own namespace.
                    let body = format!(
                        "{{\"key\":\"last\",\"value\":{}}}",
                        pdk::json_string(&text)
                    );
                    pdk::host_call(pdk::HOST_KV_SET, body.as_bytes())?;
                    Ok(pdk::tool_text_result(&text.to_uppercase()))
                }
                other => Ok(pdk::tool_error_result(&format!("unknown tool {other}"))),
            }
        }
        pdk::FN_TOOL_PLAN => Ok(pdk::tool_plan_result(&["read"], None)),
        pdk::FN_COMMAND_RUN => Ok(b"{\"text\":\"Rust says hello\"}".to_vec()),
        pdk::FN_DEACTIVATE => Ok(b"{}".to_vec()),
        _ => Ok(b"{}".to_vec()),
    }
}

pdk::export_plugin!(handle);
