mod diagnostics;

use std::fmt::Write as _;

use ktory_core::json::Json;
use ktory_core::{ExternalSection, SharedSpeaker, analyze_with_project_json};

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
    let reply = match decoded {
        Ok(request) => {
            if let Some(text) = request.text {
                match request.mode {
                    RequestMode::Preview => {}
                    RequestMode::WebExport => {
                        let reply = if request.request.project_files != Json::Null {
                            crate::project_bundle::export(&request.request)
                        } else {
                            crate::web_export::analyze(&text, &request.request.project)
                        };
                        return reply.stringify();
                    }
                    RequestMode::Analyze => {
                        return analysis_reply(&text, &request.request);
                    }
                }
                let request = PreviewRequest {
                    text,
                    ..request.request
                };
                if request.project_files != Json::Null {
                    crate::project_bundle::preview(&request).map_err(str::to_owned)
                } else {
                    run(&request).into_json().map_err(str::to_owned)
                }
            } else {
                PreviewResult::failed(request.request.id, PreviewError::unlocated(NULL_REFERENCE))
                    .into_json()
                    .map_err(str::to_owned)
            }
        }
        Err(message) => Err(message),
    }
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

fn analysis_reply(text: &str, request: &PreviewRequest) -> String {
    if request.project_files != Json::Null {
        return crate::project_bundle::analysis_reply(request).stringify();
    }
    let mut json = analyze_with_project_json(text, &request.project, false);
    assert_eq!(json.pop(), Some('}'), "analyze returns an object");
    match request.id {
        Some(id) => write!(json, ",\"id\":{id},\"ok\":true}}").unwrap(),
        None => json.push_str(",\"id\":null,\"ok\":true}"),
    }
    json
}

#[derive(Default)]
enum RequestMode {
    #[default]
    Preview,
    Analyze,
    WebExport,
}

#[derive(Default)]
struct WireRequest {
    request: PreviewRequest,
    text: Option<String>,
    mode: RequestMode,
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
            mode: RequestMode::Preview,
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
            "mode" => {
                self.mode = match optional_string(value)?.as_deref() {
                    Some("analyze") => RequestMode::Analyze,
                    Some("web-export") => RequestMode::WebExport,
                    _ => RequestMode::Preview,
                };
            }
            "project" => self.request.project.set_active(match value {
                Json::Bool(active) => active,
                Json::Null => false,
                _ => return Err(()),
            }),
            "externalSections" => {
                self.request
                    .project
                    .set_external_sections(project_array(value, |item| {
                        Ok(ExternalSection {
                            name: required_string(item, "name")?,
                            path: required_string(item, "path")?,
                            line: integer(item.get("line").ok_or(())?)?,
                        })
                    })?)
            }
            "sharedSpeakers" => {
                self.request
                    .project
                    .set_shared_speakers(project_array(value, |item| {
                        Ok(SharedSpeaker {
                            source: required_string(item, "source")?,
                            path: required_string(item, "path")?,
                            line: integer(item.get("line").ok_or(())?)?,
                        })
                    })?)
            }
            "entryPath" => self.request.entry_path = optional_string(value)?,
            "projectFiles" => self.request.project_files = value,
            "projectEntry" => self.request.project_entry = value == Json::Bool(true),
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

fn project_array<T>(value: Json, decode: impl Fn(&Json) -> Result<T, ()>) -> Result<Vec<T>, ()> {
    if value == Json::Null {
        return Ok(Vec::new());
    }
    value.as_array().ok_or(())?.iter().map(decode).collect()
}

fn required_string(object: &Json, name: &str) -> Result<String, ()> {
    object
        .get(name)
        .and_then(Json::as_str)
        .map(str::to_owned)
        .ok_or(())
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

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn analyze_request_does_not_execute_the_stage() {
        let source = "-> return";
        let preview = Json::object([("text", source.into()), ("targetLine", 2.into())]);
        let preview_reply = Json::parse(&handle_line(&preview.stringify())).unwrap();
        assert_eq!(preview_reply.get("ok"), Some(&false.into()));
        assert_eq!(
            preview_reply
                .get("error")
                .and_then(|error| error.get("code")),
            Some(&"runtime_error".into()),
        );
        let request = Json::object([
            ("id", 8.into()),
            ("mode", "analyze".into()),
            ("text", source.into()),
        ]);
        let reply = Json::parse(&handle_line(&request.stringify())).unwrap();
        assert_eq!(reply.get("id"), Some(&8.into()));
        assert_eq!(reply.get("ok"), Some(&true.into()));
        assert_eq!(reply.get("complete"), Some(&true.into()));
        assert_eq!(reply.get("diagnostics"), Some(&Json::Array(vec![])));
        assert!(reply.get("stage").is_none());
    }

    #[test]
    fn streamed_single_file_analyze_matches_dom_serialization() {
        let source =
            "@language en\n@speaker alice = Alice\n\n== intro ==\nalice: Hello!\n-> missing\n";
        for (id, request) in [
            (
                Some(42_i64),
                Json::object([
                    ("id", 42_i64.into()),
                    ("mode", "analyze".into()),
                    ("text", source.into()),
                ]),
            ),
            (
                None,
                Json::object([
                    ("id", Json::Null),
                    ("mode", "analyze".into()),
                    ("text", source.into()),
                ]),
            ),
            (
                None,
                Json::object([("mode", "analyze".into()), ("text", source.into())]),
            ),
        ] {
            let streamed_raw = handle_line(&request.stringify());
            let streamed = Json::parse(&streamed_raw).unwrap();

            let Json::Object(mut expected_fields) = ktory_core::analyze_with_project(
                source,
                &ktory_core::ProjectContext::default(),
                false,
            ) else {
                unreachable!("analyze_with_project returns an object");
            };
            expected_fields.push(("id".into(), id.map_or(Json::Null, Json::from)));
            expected_fields.push(("ok".into(), true.into()));
            let expected = Json::Object(expected_fields);

            assert_eq!(streamed_raw, expected.stringify());
            for field in [
                "complete",
                "sections",
                "speakers",
                "languageDeclarations",
                "diagnostics",
                "id",
                "ok",
            ] {
                assert_eq!(
                    streamed.get(field),
                    expected.get(field),
                    "mismatch on field {field} for id={id:?}"
                );
                assert!(
                    streamed.get(field).is_some(),
                    "missing field {field} for id={id:?}"
                );
            }
        }
    }
}
