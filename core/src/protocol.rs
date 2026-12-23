use std::fmt::Write;

use ktory_core::json::Json;
use ktory_core::{ExternalSection, SharedSpeaker, analyze_with_project_json};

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
        .and_then(|json| {
            validate_surrogates(line)?;
            match json {
                Json::Object(fields) => decode_fields(fields),
                _ => Err("Request must be a JSON object.".into()),
            }
        });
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
                PreviewResult::failed(request.request.id, PreviewError::unlocated(MISSING_TEXT))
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
    reply.stringify()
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

fn validate_surrogates(line: &str) -> Result<(), String> {
    let bytes = line.as_bytes();
    if !bytes.contains(&b'\\') {
        return Ok(());
    }
    let mut i = 0;
    let mut in_string = false;
    while i < bytes.len() {
        if !in_string {
            if bytes[i] == b'"' {
                in_string = true;
            }
            i += 1;
            continue;
        }
        match bytes[i] {
            b'"' => {
                in_string = false;
                i += 1;
            }
            b'\\' => {
                if bytes.get(i + 1) == Some(&b'u')
                    && let Some(unit) = parse_hex4(bytes.get(i + 2..i + 6))
                {
                    i += 6;
                    if (0xD800..=0xDBFF).contains(&unit) {
                        let low = bytes
                            .get(i..i + 6)
                            .filter(|next| next[0] == b'\\' && next[1] == b'u')
                            .and_then(|next| parse_hex4(Some(&next[2..6])));
                        if let Some(low) = low
                            && (0xDC00..=0xDFFF).contains(&low)
                        {
                            i += 6;
                        } else {
                            return Err("Invalid JSON: unpaired high surrogate escape.".into());
                        }
                    } else if (0xDC00..=0xDFFF).contains(&unit) {
                        return Err("Invalid JSON: unpaired low surrogate escape.".into());
                    }
                    continue;
                }
                i += 2;
            }
            _ => i += 1,
        }
    }
    Ok(())
}

fn parse_hex4(bytes: Option<&[u8]>) -> Option<u16> {
    let bytes = bytes?;
    let mut value = 0u16;
    for &byte in bytes {
        let digit = match byte {
            b'0'..=b'9' => byte - b'0',
            b'a'..=b'f' => byte - b'a' + 10,
            b'A'..=b'F' => byte - b'A' + 10,
            _ => return None,
        };
        value = (value << 4) | u16::from(digit);
    }
    Some(value)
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
        let valid_unicode = "@defaultLang: zh\n@speaker alice: zh=爱丽丝 | en=Alice\n\n=== intro ===\n  alice: 你好 <world> & '朋友' 😀\n  -> missing\n";
        let invalid_syntax = "=== bad name ===\n->\n";

        for source in [valid_unicode, invalid_syntax] {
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

        // Valid Unicode via raw JSON surrogate pair escape emits unescaped UTF-8 and matches DOM.
        let surrogate_raw = handle_line(
            r#"{"id":7,"mode":"analyze","text":"@defaultLang: zh\n@speaker alice: zh=爱丽丝\n=== 序幕 ===\n  alice: 你好 <world> & \uD83D\uDE00"}"#,
        );
        assert!(
            surrogate_raw.contains("爱丽丝")
                && surrogate_raw.contains("序幕")
                && !surrogate_raw.contains("\\u"),
            "unexpected escaping in streamed reply: {surrogate_raw}"
        );
        let decoded_text =
            "@defaultLang: zh\n@speaker alice: zh=爱丽丝\n=== 序幕 ===\n  alice: 你好 <world> & 😀";
        let Json::Object(mut expected_fields) = ktory_core::analyze_with_project(
            decoded_text,
            &ktory_core::ProjectContext::default(),
            false,
        ) else {
            unreachable!("analyze_with_project returns an object");
        };
        expected_fields.push(("id".into(), 7_i64.into()));
        expected_fields.push(("ok".into(), true.into()));
        assert_eq!(surrogate_raw, Json::Object(expected_fields).stringify());
    }

    #[test]
    fn analyze_mode_rejects_invalid_inputs_with_request_error_envelope() {
        for payload in [
            r#"{"id":9,"mode":"analyze"}"#,
            r#"{"id":9,"mode":"analyze","text":null}"#,
        ] {
            let reply = Json::parse(&handle_line(payload)).unwrap();
            assert_eq!(reply.get("id"), Some(&9.into()), "payload: {payload}");
            assert_eq!(reply.get("ok"), Some(&false.into()), "payload: {payload}");
            let error = reply.get("error").unwrap();
            assert_eq!(error.get("code"), Some(&"request_error".into()));
            assert_eq!(error.get("message"), Some(&MISSING_TEXT.into()));
        }

        for payload in [
            r#"{"id":9,"mode":"analyze","text":"\uD800"}"#,
            r#"{"id":9,"mode":"analyze","text":123}"#,
            r#"{"id":9,"mode":"analyze","project":"yes","text":": hi"}"#,
        ] {
            let reply = Json::parse(&handle_line(payload)).unwrap();
            assert_eq!(reply.get("id"), Some(&Json::Null), "payload: {payload}");
            assert_eq!(reply.get("ok"), Some(&false.into()), "payload: {payload}");
            assert_eq!(reply.get("stage"), Some(&Json::Null), "payload: {payload}");
            assert_eq!(reply.get("timing"), Some(&Json::Null), "payload: {payload}");
            let error = reply.get("error").unwrap();
            assert_eq!(error.get("code"), Some(&"request_error".into()));
        }
    }

    #[test]
    fn streamed_single_file_analyze_preserves_project_context_parity() {
        let source = "@defaultLang: zh\nalice: 开篇\n=> Étage\n";
        let request = Json::object([
            ("id", 15_i64.into()),
            ("mode", "analyze".into()),
            ("text", source.into()),
            ("project", true.into()),
            (
                "externalSections",
                Json::Array(vec![Json::object([
                    ("name", "étage".into()),
                    ("path", "scenes/塔.ktr".into()),
                    ("line", 41.into()),
                ])]),
            ),
            (
                "sharedSpeakers",
                Json::Array(vec![Json::object([
                    ("source", "@speaker alice: zh=爱丽丝 | en=Alice".into()),
                    ("path", "speakers.ktr".into()),
                    ("line", 20.into()),
                ])]),
            ),
        ]);
        let streamed_raw = handle_line(&request.stringify());

        let mut project = ktory_core::ProjectContext::default();
        project.set_active(true);
        project.set_external_sections(vec![ExternalSection {
            name: "étage".into(),
            path: "scenes/塔.ktr".into(),
            line: 41,
        }]);
        project.set_shared_speakers(vec![SharedSpeaker {
            source: "@speaker alice: zh=爱丽丝 | en=Alice".into(),
            path: "speakers.ktr".into(),
            line: 20,
        }]);
        let Json::Object(mut expected_fields) =
            ktory_core::analyze_with_project(source, &project, false)
        else {
            unreachable!("analyze_with_project returns an object");
        };
        expected_fields.push(("id".into(), 15_i64.into()));
        expected_fields.push(("ok".into(), true.into()));
        assert_eq!(streamed_raw, Json::Object(expected_fields).stringify());
    }

    #[test]
    fn multi_file_analyze_filters_diagnostics_and_reports_project_metadata() {
        let main_source = "@defaultLang: en\n: Hello\n-> other.ktr#Missing\n";
        let project_files = Json::object([
            ("_project.ktr", "@title: en=Demo\n".into()),
            ("main.ktr", main_source.into()),
            ("other.ktr", "=== Room ===\n  : Inside\n".into()),
        ]);

        let main_request = Json::object([
            ("id", 21_i64.into()),
            ("mode", "analyze".into()),
            ("text", main_source.into()),
            ("entryPath", "main.ktr".into()),
            ("projectFiles", project_files.clone()),
        ]);
        let main_reply = Json::parse(&handle_line(&main_request.stringify())).unwrap();
        assert_eq!(main_reply.get("id"), Some(&21_i64.into()));
        assert_eq!(main_reply.get("ok"), Some(&true.into()));
        assert!(main_reply.get("languageDeclarations").is_some());
        assert!(main_reply.get("languages").is_none());
        assert!(main_reply.get("projectDefinitions").is_some());
        assert!(main_reply.get("projectFiles").is_some());
        let diagnostics = main_reply
            .get("diagnostics")
            .and_then(Json::as_array)
            .unwrap();
        assert!(
            diagnostics
                .iter()
                .all(|d| d.get("code").and_then(Json::as_str) != Some("external_section")),
            "expected external_section filtered out: {diagnostics:?}"
        );
        assert!(
            diagnostics.iter().any(|d| {
                d.get("params")
                    .and_then(|p| p.get("path"))
                    .and_then(Json::as_str)
                    == Some("main.ktr")
            }),
            "expected project diagnostic with params.path: {diagnostics:?}"
        );

        let manifest_request = Json::object([
            ("id", 22_i64.into()),
            ("mode", "analyze".into()),
            ("text", "@title: en=Demo\n".into()),
            ("entryPath", "_project.ktr".into()),
            ("projectFiles", project_files),
        ]);
        let manifest_reply = Json::parse(&handle_line(&manifest_request.stringify())).unwrap();
        assert_eq!(manifest_reply.get("id"), Some(&22_i64.into()));
        assert_eq!(manifest_reply.get("ok"), Some(&true.into()));
    }

    #[test]
    fn web_export_handles_single_file_and_multi_file_projects() {
        let single_request = Json::object([
            ("mode", "web-export".into()),
            ("text", "@defaultLang: en\n: Hello world\n".into()),
        ]);
        let single_reply = Json::parse(&handle_line(&single_request.stringify())).unwrap();
        assert_eq!(single_reply.get("ok"), Some(&true.into()));
        assert!(single_reply.get("export").is_some());

        let multi_request = Json::object([
            ("mode", "web-export".into()),
            (
                "text",
                "@defaultLang: en\n: Entry\n-> other.ktr#Room\n".into(),
            ),
            ("entryPath", "main.ktr".into()),
            ("projectEntry", true.into()),
            (
                "projectFiles",
                Json::object([
                    (
                        "main.ktr",
                        "@defaultLang: en\n: Entry\n-> other.ktr#Room\n".into(),
                    ),
                    ("other.ktr", "=== Room ===\n  : Inside\n".into()),
                ]),
            ),
        ]);
        let multi_reply = Json::parse(&handle_line(&multi_request.stringify())).unwrap();
        assert_eq!(multi_reply.get("ok"), Some(&true.into()));
        let export = multi_reply.get("export").unwrap();
        assert_eq!(export.get("entryPath"), Some(&"main.ktr".into()));
        assert_eq!(
            export.get("files"),
            Some(&Json::Array(vec!["main.ktr".into(), "other.ktr".into()]))
        );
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

    #[test]
    fn finite_floats_round_trip_bit_for_bit_across_wait_and_bg() {
        let positive_literals = ["2.9802322387695312e-8", "4.1045368012983762e-289"];
        for literal in positive_literals {
            let expected: f64 = literal.parse().unwrap();

            // Positive values through .wait(...) -> timing.minimumHold
            let wait_request = Json::object([
                ("id", 1.into()),
                ("text", format!(": hello .wait({literal})").into()),
                ("targetLine", 1.into()),
            ]);
            let wait_reply = Json::parse(&handle_line(&wait_request.stringify())).unwrap();
            assert_eq!(wait_reply.get("ok"), Some(&true.into()), "wait({literal})");
            let Json::Number(hold_num) = wait_reply
                .get("timing")
                .and_then(|t| t.get("minimumHold"))
                .unwrap()
            else {
                panic!("expected minimumHold number for wait({literal})");
            };
            let hold_decoded: f64 = hold_num.parse().unwrap();
            assert_eq!(
                hold_decoded.to_bits(),
                expected.to_bits(),
                "wait({literal}) minimumHold encoded as {hold_num}"
            );

            // Both signs through .bg(...) -> stage.events[0].positionalArgs[0]
            for signed in [literal.to_owned(), format!("-{literal}")] {
                let expected_signed: f64 = signed.parse().unwrap();
                let bg_request = Json::object([
                    ("id", 2.into()),
                    ("text", format!("#.bg({signed})").into()),
                    ("targetLine", 1.into()),
                ]);
                let bg_reply = Json::parse(&handle_line(&bg_request.stringify())).unwrap();
                assert_eq!(bg_reply.get("ok"), Some(&true.into()), "bg({signed})");
                let events = bg_reply
                    .get("stage")
                    .and_then(|s| s.get("events"))
                    .and_then(Json::as_array)
                    .unwrap();
                let Json::Number(bg_num) = &events[0]
                    .get("positionalArgs")
                    .and_then(Json::as_array)
                    .unwrap()[0]
                else {
                    panic!("expected number arg for bg({signed})");
                };
                let bg_decoded: f64 = bg_num.parse().unwrap();
                assert_eq!(
                    bg_decoded.to_bits(),
                    expected_signed.to_bits(),
                    "bg({signed}) encoded as {bg_num}"
                );
            }
        }
    }

    #[test]
    fn rejects_unpaired_surrogate_escapes_with_request_error() {
        let rejected = [
            r#"{"text":"\uD800"}"#,
            r#"{"text":": \ud800"}"#,
            r#"{"text":": \uD800a"}"#,
            r#"{"text":": \uD800\uD800"}"#,
            r#"{"text":": \uD800\u0041"}"#,
            r#"{"text":": \uD800\\uDC00"}"#,
            r#"{"text":": \\\uD800"}"#,
            r#"{"text":"\uDC00"}"#,
            r#"{"text":": \udc00"}"#,
            r#"{"text":": \uDC00\uD800"}"#,
            r#"{"text":": \uD83D\uDE00\uDC00"}"#,
            r#"{"\uD800":": hi","text":": hi"}"#,
        ];
        for payload in rejected {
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
                message.contains("surrogate"),
                "payload {payload}: unexpected message {message:?}"
            );
        }
    }

    #[test]
    fn accepts_valid_surrogate_pair_escaped_backslash_and_replacement_char() {
        let cases = [
            (r#"{"id":1,"text":": \uD83D\uDE00","targetLine":1}"#, "😀"),
            (r#"{"id":2,"text":": \ud83d\ude00","targetLine":1}"#, "😀"),
            (r#"{"id":3,"text":": \\uD800","targetLine":1}"#, r"\uD800"),
            (r#"{"id":4,"text":": \\\\uDC00","targetLine":1}"#, r"\uDC00"),
            (r#"{"id":5,"text":": \uFFFD","targetLine":1}"#, "\u{FFFD}"),
            (
                "{\"id\":6,\"text\":\": \u{FFFD}\",\"targetLine\":1}",
                "\u{FFFD}",
            ),
        ];
        for (payload, expected_text) in cases {
            let reply = Json::parse(&handle_line(payload)).unwrap();
            assert_eq!(reply.get("ok"), Some(&true.into()), "payload: {payload}");
            let items = reply.get("items").and_then(Json::as_array).unwrap();
            assert_eq!(
                items[0].get("text"),
                Some(&expected_text.into()),
                "payload: {payload}"
            );
        }
    }
}
