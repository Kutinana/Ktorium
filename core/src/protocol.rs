use ktory_core::json::Json;
use ktory_core::{ExternalSection, SharedSpeaker, analyze_with_project};

use crate::{PreviewError, PreviewRequest, PreviewResult, run};

const MISSING_TEXT: &str = "Request is missing required 'text' field.";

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
    let decoded = Json::parse(line)
        .map_err(|err| format!("Invalid JSON: {err}"))
        .and_then(|json| match json {
            Json::Object(fields) => decode_fields(fields),
            _ => Err("Request must be a JSON object.".into()),
        });
    let reply = decoded
        .and_then(|request| {
            let result = if let Some(text) = request.text {
                match request.mode {
                    RequestMode::Preview => {}
                    RequestMode::WebExport => {
                        if request.request.project_files != Json::Null {
                            return Ok(crate::project_bundle::export(&request.request));
                        }
                        return Ok(crate::web_export::analyze(&text, &request.request.project));
                    }
                    RequestMode::Analyze => {
                        return Ok(analysis_reply(&text, &request.request));
                    }
                }
                let request = PreviewRequest {
                    text,
                    ..request.request
                };
                if request.project_files != Json::Null {
                    return crate::project_bundle::preview(&request).map_err(str::to_owned);
                }
                run(&request)
            } else {
                PreviewResult::failed(request.request.id, PreviewError::unlocated(MISSING_TEXT))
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
    reply.stringify()
}

fn analysis_reply(text: &str, request: &PreviewRequest) -> Json {
    if request.project_files != Json::Null {
        return crate::project_bundle::analysis_reply(request);
    }
    let Json::Object(mut analysis) = analyze_with_project(text, &request.project, false) else {
        unreachable!("analyze returns an object");
    };
    for (name, _) in &mut analysis {
        if name == "languages" {
            *name = "languageDeclarations".into();
            break;
        }
    }
    analysis.push(("id".into(), request.id.map_or(Json::Null, Json::from)));
    analysis.push(("ok".into(), true.into()));
    Json::Object(analysis)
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

fn decode_fields(fields: Vec<(String, Json)>) -> Result<WireRequest, String> {
    let mut request = WireRequest::new();
    for (name, value) in fields {
        request.set(&name, value)?;
    }
    Ok(request)
}

impl WireRequest {
    fn new() -> Self {
        // Wire requests default omitted targetLine to 0, whereas the in-process
        // PreviewRequest defaults target_line to 1.
        Self {
            request: PreviewRequest {
                target_line: 0,
                ..PreviewRequest::default()
            },
            text: None,
            mode: RequestMode::Preview,
        }
    }

    fn set(&mut self, name: &str, value: Json) -> Result<(), String> {
        match name {
            "id" => {
                self.request.id = if value == Json::Null {
                    None
                } else {
                    Some(integer(&value, "id")?)
                }
            }
            "text" => self.text = optional_string(value, "text")?,
            "mode" => {
                self.mode = match optional_string(value, "mode")?.as_deref() {
                    Some("analyze") => RequestMode::Analyze,
                    Some("web-export") => RequestMode::WebExport,
                    _ => RequestMode::Preview,
                };
            }
            "project" => self.request.project.set_active(match value {
                Json::Bool(active) => active,
                Json::Null => false,
                _ => return Err("Field 'project' must be a boolean or null.".into()),
            }),
            "externalSections" => self.request.project.set_external_sections(project_array(
                value,
                "externalSections",
                |item| {
                    Ok(ExternalSection {
                        name: required_string(item, "externalSections", "name")?,
                        path: required_string(item, "externalSections", "path")?,
                        line: required_integer(item, "externalSections", "line")?,
                    })
                },
            )?),
            "sharedSpeakers" => self.request.project.set_shared_speakers(project_array(
                value,
                "sharedSpeakers",
                |item| {
                    Ok(SharedSpeaker {
                        source: required_string(item, "sharedSpeakers", "source")?,
                        path: required_string(item, "sharedSpeakers", "path")?,
                        line: required_integer(item, "sharedSpeakers", "line")?,
                    })
                },
            )?),
            "entryPath" => self.request.entry_path = optional_string(value, "entryPath")?,
            "projectFiles" => self.request.project_files = value,
            "projectEntry" => self.request.project_entry = value == Json::Bool(true),
            "entryBlock" => self.request.entry_block = optional_string(value, "entryBlock")?,
            "targetLine" => self.request.target_line = integer(&value, "targetLine")?,
            "choicePath" => {
                self.request.choice_path = match value {
                    Json::Null => Vec::new(),
                    Json::Array(values) => values
                        .iter()
                        .map(|v| integer(v, "choicePath"))
                        .collect::<Result<_, _>>()?,
                    _ => {
                        return Err(
                            "Field 'choicePath' must be an array of integers or null.".into()
                        );
                    }
                }
            }
            "locale" => self.request.locale = optional_string(value, "locale")?,
            "secondaryLocale" => {
                self.request.secondary_locale = optional_string(value, "secondaryLocale")?;
            }
            "extraSteps" => self.request.extra_steps = integer(&value, "extraSteps")?,
            _ => {}
        }
        Ok(())
    }
}

fn project_array<T>(
    value: Json,
    field: &str,
    decode: impl Fn(&Json) -> Result<T, String>,
) -> Result<Vec<T>, String> {
    if value == Json::Null {
        return Ok(Vec::new());
    }
    value
        .as_array()
        .ok_or_else(|| format!("Field '{field}' must be an array or null."))?
        .iter()
        .map(decode)
        .collect()
}

fn required_string(object: &Json, parent: &str, name: &str) -> Result<String, String> {
    object
        .get(name)
        .and_then(Json::as_str)
        .map(str::to_owned)
        .ok_or_else(|| format!("Field '{parent}.{name}' must be a string."))
}

fn required_integer<T: std::str::FromStr>(
    object: &Json,
    parent: &str,
    name: &str,
) -> Result<T, String> {
    let value = object
        .get(name)
        .ok_or_else(|| format!("Field '{parent}.{name}' is required and must be an integer."))?;
    integer(value, &format!("{parent}.{name}"))
}

fn integer<T: std::str::FromStr>(value: &Json, field: &str) -> Result<T, String> {
    match value {
        Json::Number(text) => text
            .parse()
            .map_err(|_| format!("Field '{field}' must be an integer.")),
        _ => Err(format!("Field '{field}' must be an integer.")),
    }
}

fn optional_string(value: Json, field: &str) -> Result<Option<String>, String> {
    match value {
        Json::String(text) => Ok(Some(text)),
        Json::Null => Ok(None),
        _ => Err(format!("Field '{field}' must be a string or null.")),
    }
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
    fn preview_replies_emit_utf8_without_javascript_escaping() {
        let request = Json::object([
            ("id", 3.into()),
            ("text", ": 你好 <world> & '朋友' 😀".into()),
            ("targetLine", 1.into()),
        ]);
        let raw = handle_line(&request.stringify());
        assert!(raw.contains("你好 <world> & '朋友' 😀"), "raw reply: {raw}");
        assert!(!raw.contains("\\u"), "unexpected \\u escape in: {raw}");
    }

    #[test]
    fn missing_text_returns_request_error_with_id() {
        for payload in [r#"{"id":7}"#, r#"{"id":7,"text":null}"#] {
            let reply = Json::parse(&handle_line(payload)).unwrap();
            assert_eq!(reply.get("id"), Some(&7.into()));
            assert_eq!(reply.get("ok"), Some(&false.into()));
            let error = reply.get("error").unwrap();
            assert_eq!(error.get("code"), Some(&"request_error".into()));
            assert_eq!(error.get("message"), Some(&MISSING_TEXT.into()));
        }
    }

    #[test]
    fn invalid_frames_return_plain_request_error_envelope() {
        let cases = [
            ("{not json", "Invalid JSON"),
            ("[]", "JSON object"),
            ("null", "JSON object"),
            (r#"{"text":true}"#, "'text'"),
            (r#"{"targetLine":"1"}"#, "'targetLine'"),
            (r#"{"choicePath":"bad"}"#, "'choicePath'"),
            (r#"{"project":1}"#, "'project'"),
            (r#"{"externalSections":[{}]}"#, "'externalSections.name'"),
        ];
        for (payload, expected) in cases {
            let reply = Json::parse(&handle_line(payload)).unwrap();
            assert_eq!(reply.get("id"), Some(&Json::Null), "payload: {payload}");
            assert_eq!(reply.get("ok"), Some(&false.into()), "payload: {payload}");
            assert_eq!(reply.get("stage"), Some(&Json::Null), "payload: {payload}");
            assert_eq!(reply.get("timing"), Some(&Json::Null), "payload: {payload}");
            assert!(reply.get("items").is_none(), "payload: {payload}");
            let error = reply.get("error").unwrap();
            assert_eq!(
                error.get("code"),
                Some(&"request_error".into()),
                "payload: {payload}"
            );
            let message = error.get("message").and_then(Json::as_str).unwrap();
            assert!(
                message.contains(expected),
                "payload {payload}: expected {expected:?} in {message:?}"
            );
        }
    }

    #[test]
    fn non_finite_timing_returns_domain_error() {
        let timing = crate::PreviewTiming {
            kind: "line",
            minimum_hold: f64::INFINITY,
            auto_advance: None,
            reading: None,
        };
        let mut result = PreviewResult::failed(Some(1), PreviewError::unlocated("unused"));
        result.timing = Some(timing);
        let err = result.into_json().unwrap_err();
        assert_eq!(err, "Timing values must be finite numbers.");
    }
}
