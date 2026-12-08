mod diagnostics;

use std::fmt::Write as _;

use ktory_core::json::Json;

use crate::{PreviewError, PreviewRequest, PreviewResult, run};

const NULL_REFERENCE: &str = "Object reference not set to an instance of an object.";

/// Handles a request line with an optional LF, CRLF or CR and returns a reply ending in LF.
pub fn reply_line(line: &[u8]) -> String {
    let line = line
        .strip_suffix(b"\r\n")
        .or_else(|| line.strip_suffix(b"\n"))
        .or_else(|| line.strip_suffix(b"\r"))
        .unwrap_or(line);
    let mut reply = handle_line(&String::from_utf8_lossy(line));
    reply.push('\n');
    reply
}

/// Handles one JSON Lines frame, without its line terminator.
pub fn handle_line(line: &str) -> String {
    let decoded = if line
        .as_bytes()
        .windows(3)
        .any(|s| s == b"\\ud" || s == b"\\uD")
    {
        // The Core JSON API replaces unpaired surrogates. The reference rejects
        // them in property names and in values deserialized as strings.
        diagnostics::decode(line)
    } else {
        Json::parse(line)
            .ok()
            .and_then(|json| match json {
                Json::Object(fields) => decode_fields(fields).ok(),
                _ => None,
            })
            .map_or_else(|| diagnostics::decode(line), Ok)
    };
    let reply = decoded
        .and_then(|request| {
            let result = if let Some(text) = request.text {
                run(&PreviewRequest {
                    text,
                    ..request.request
                })
            } else {
                PreviewResult::failed(request.request.id, PreviewError::unlocated(NULL_REFERENCE))
            };
            result.into_json().map_err(str::to_owned)
        })
        .unwrap_or_else(|message| {
            Json::object([
                ("id", Json::Null),
                ("ok", false.into()),
                ("error", PreviewError::unlocated(message).into_json()),
                ("stage", Json::Null),
                ("timing", Json::Null),
            ])
        });
    encode(reply)
}

#[derive(Default)]
struct WireRequest {
    request: PreviewRequest,
    text: Option<String>,
}

fn decode_fields(fields: Vec<(String, Json)>) -> Result<WireRequest, ()> {
    let mut request = WireRequest::new();
    for (name, value) in fields {
        request.set(&name, value)?;
    }
    Ok(request)
}

impl WireRequest {
    fn new() -> Self {
        // STJ's generated constructor passes default(T) for omitted properties
        // with init accessors. The in-process PreviewRequest has its own defaults.
        Self {
            request: PreviewRequest {
                target_line: 0,
                ..PreviewRequest::default()
            },
            text: None,
        }
    }

    fn set(&mut self, name: &str, value: Json) -> Result<(), ()> {
        match name {
            "id" => {
                self.request.id = if value == Json::Null {
                    None
                } else {
                    Some(integer(&value)?)
                }
            }
            "text" => self.text = optional_string(value)?,
            "entryBlock" => self.request.entry_block = optional_string(value)?,
            "targetLine" => self.request.target_line = integer(&value)?,
            "choicePath" => {
                self.request.choice_path = match value {
                    Json::Null => Vec::new(),
                    Json::Array(values) => values.iter().map(integer).collect::<Result<_, _>>()?,
                    _ => return Err(()),
                }
            }
            "locale" => self.request.locale = optional_string(value)?,
            "secondaryLocale" => self.request.secondary_locale = optional_string(value)?,
            "extraSteps" => self.request.extra_steps = integer(&value)?,
            _ => {}
        }
        Ok(())
    }
}

fn integer<T: std::str::FromStr>(value: &Json) -> Result<T, ()> {
    match value {
        Json::Number(text) => text.parse().map_err(|_| ()),
        _ => Err(()),
    }
}

fn optional_string(value: Json) -> Result<Option<String>, ()> {
    match value {
        Json::String(text) => Ok(Some(text)),
        Json::Null => Ok(None),
        _ => Err(()),
    }
}

fn encode(value: Json) -> String {
    let json = value.stringify();
    // Apply the default JavaScriptEncoder escapes to the Core writer's strings.
    let mut output = String::with_capacity(json.len());
    let mut chars = json.chars();
    let mut in_string = false;
    while let Some(c) = chars.next() {
        match c {
            '"' => {
                in_string = !in_string;
                output.push(c);
            }
            '\\' => match chars.next().expect("JSON writer emits complete escapes") {
                '"' => output.push_str("\\u0022"),
                'u' => {
                    output.push_str("\\u");
                    for hex in chars.by_ref().take(4) {
                        output.push(hex.to_ascii_uppercase());
                    }
                }
                escaped => {
                    output.push('\\');
                    output.push(escaped);
                }
            },
            c if in_string
                && (!c.is_ascii()
                    || matches!(c, '<' | '>' | '&' | '\'' | '+' | '`' | '\u{7f}')) =>
            {
                for unit in c.encode_utf16(&mut [0; 2]) {
                    write!(output, "\\u{unit:04X}").unwrap();
                }
            }
            _ => output.push(c),
        }
    }
    output
}
