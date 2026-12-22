use std::io::{BufRead, BufReader, Write};
use std::process::{Child, ChildStdin, Command, Stdio};
use std::sync::mpsc::{self, Receiver};
use std::thread;
use std::time::{Duration, Instant};

use ktory_core::json::Json;
use ktory_core_host::{PreviewItem, PreviewRequest, run};

const TIMEOUT: Duration = Duration::from_secs(10);

struct Host {
    child: Child,
    stdin: Option<ChildStdin>,
    replies: Receiver<Vec<u8>>,
}

impl Host {
    fn start() -> Self {
        let mut child = Command::new(env!("CARGO_BIN_EXE_ktory-core-host"))
            .stdin(Stdio::piped())
            .stdout(Stdio::piped())
            .stderr(Stdio::piped())
            .spawn()
            .unwrap();
        let stdout = child.stdout.take().unwrap();
        let (sender, replies) = mpsc::channel();
        thread::spawn(move || {
            let mut reader = BufReader::new(stdout);
            loop {
                let mut line = Vec::new();
                if reader.read_until(b'\n', &mut line).unwrap() == 0 || sender.send(line).is_err() {
                    break;
                }
            }
        });
        Self {
            stdin: child.stdin.take(),
            child,
            replies,
        }
    }

    fn write(&mut self, frame: &str) {
        let stdin = self.stdin.as_mut().unwrap();
        stdin.write_all(frame.as_bytes()).unwrap();
        stdin.flush().unwrap();
    }

    fn reply(&self) -> Json {
        let bytes = self
            .replies
            .recv_timeout(TIMEOUT)
            .expect("host must flush every reply");
        assert!(!bytes.starts_with(b"\xef\xbb\xbf"));
        assert!(bytes.ends_with(b"\n") && !bytes.ends_with(b"\r\n"));
        Json::parse(std::str::from_utf8(&bytes).unwrap()).unwrap()
    }

    fn close(&mut self) {
        self.stdin.take();
    }

    fn assert_clean_exit(mut self) {
        self.close();
        let deadline = Instant::now() + TIMEOUT;
        let status = loop {
            if let Some(status) = self.child.try_wait().unwrap() {
                break status;
            }
            assert!(Instant::now() < deadline, "host did not exit after EOF");
            thread::sleep(Duration::from_millis(5));
        };
        assert!(status.success(), "{status}");
        assert!(matches!(
            self.replies.recv_timeout(TIMEOUT),
            Err(mpsc::RecvTimeoutError::Disconnected)
        ));
        assert!(io_read(self.child.stderr.take().unwrap()).is_empty());
    }
}

impl Drop for Host {
    fn drop(&mut self) {
        let _ = self.child.kill();
        let _ = self.child.wait();
    }
}

fn io_read(mut stream: impl std::io::Read) -> Vec<u8> {
    let mut bytes = Vec::new();
    stream.read_to_end(&mut bytes).unwrap();
    bytes
}

fn field<'a>(json: &'a Json, name: &str) -> &'a Json {
    json.get(name)
        .unwrap_or_else(|| panic!("missing property {name}"))
}

fn exchange(host: &mut Host, request: Json) -> Json {
    host.write(&(request.stringify() + "\n"));
    host.reply()
}

fn external_sections(entries: &[(&str, &str, u32)]) -> Json {
    Json::Array(
        entries
            .iter()
            .map(|(name, path, line)| {
                Json::object([
                    ("name", (*name).into()),
                    ("path", (*path).into()),
                    ("line", (*line).into()),
                ])
            })
            .collect(),
    )
}

fn shared_speakers(entries: &[(&str, &str, u32)]) -> Json {
    Json::Array(
        entries
            .iter()
            .map(|(source, path, line)| {
                Json::object([
                    ("source", (*source).into()),
                    ("path", (*path).into()),
                    ("line", (*line).into()),
                ])
            })
            .collect(),
    )
}

fn analysis_diagnostic<'a>(analysis: &'a Json, code: &str) -> &'a Json {
    field(analysis, "diagnostics")
        .as_array()
        .expect("analysis diagnostics")
        .iter()
        .find(|item| field(item, "code").as_str() == Some(code))
        .unwrap_or_else(|| panic!("expected {code} in {}", analysis.stringify()))
}

#[test]
#[cfg_attr(target_arch = "wasm32", ignore = "requires a native child process")]
fn analyzes_and_previews_project_context_at_original_source_lines() {
    let mut host = Host::start();
    let source = "@defaultLang: zh\r\nalice: 开篇\r\n=> Étage\r\n: 未到达";
    let sections = external_sections(&[("étage", "scenes/塔.ktr", 41)]);
    let speakers = shared_speakers(&[(
        "@speaker alice: zh=爱丽丝 | en=Alice\n  .portrait(\"profile\")",
        "speakers.ktr",
        20,
    )]);
    let analysis = exchange(
        &mut host,
        Json::object([
            ("id", 10.into()),
            ("mode", "analyze".into()),
            ("text", source.into()),
            ("externalSections", sections.clone()),
            ("sharedSpeakers", speakers.clone()),
        ]),
    );
    assert_eq!(field(&analysis, "id"), &10.into());
    assert_eq!(field(&analysis, "ok"), &true.into());
    assert_eq!(field(&analysis, "complete"), &true.into());
    assert_eq!(field(&analysis, "speakers").as_array().unwrap().len(), 0);
    let shared = &field(&analysis, "sharedSpeakers").as_array().unwrap()[0];
    assert_eq!(field(shared, "path"), &"speakers.ktr".into());
    assert_eq!(field(shared, "line"), &20.into());
    assert_eq!(field(field(shared, "names"), "en"), &"Alice".into());
    let declarations = field(&analysis, "languageDeclarations").as_array().unwrap();
    assert_eq!(field(&declarations[0], "line"), &1.into());
    let handoff = analysis_diagnostic(&analysis, "external_section");
    assert_eq!(field(handoff, "severity"), &3.into());
    assert_eq!(field(handoff, "line"), &3.into());
    assert_eq!(field(field(handoff, "params"), "action"), &"call".into());
    assert_eq!(
        field(field(handoff, "params"), "path"),
        &"scenes/塔.ktr".into()
    );
    assert_eq!(field(field(handoff, "params"), "relatedLine"), &41.into());

    let before = exchange(
        &mut host,
        Json::object([
            ("text", source.into()),
            ("targetLine", 2.into()),
            ("locale", "en".into()),
            ("externalSections", sections.clone()),
            ("sharedSpeakers", speakers.clone()),
        ]),
    );
    assert_eq!(field(&before, "ok"), &true.into());
    let opening = &field(&before, "items").as_array().unwrap()[0];
    assert_eq!(field(opening, "lineNumber"), &2.into());
    assert_eq!(field(opening, "speakerName"), &"Alice".into());
    let events = field(field(&before, "stage"), "events").as_array().unwrap();
    assert!(
        events
            .iter()
            .any(|event| field(event, "lineNumber") == &2.into()
                && field(event, "name") == &"portrait".into())
    );

    let crossed = exchange(
        &mut host,
        Json::object([
            ("text", source.into()),
            ("targetLine", 4.into()),
            ("externalSections", sections),
            ("sharedSpeakers", speakers),
        ]),
    );
    assert_eq!(field(&crossed, "ok"), &false.into());
    let crossed = field(&crossed, "error");
    assert_eq!(field(crossed, "code"), field(handoff, "code"));
    assert_eq!(field(crossed, "line"), field(handoff, "line"));
    assert_eq!(field(crossed, "params"), field(handoff, "params"));

    let direct = exchange(
        &mut host,
        Json::object([
            (
                "text",
                ": intro\n-> Étage\n=== Local ===\n  : 本地正文".into(),
            ),
            ("entryBlock", "Local".into()),
            ("targetLine", 4.into()),
            (
                "externalSections",
                external_sections(&[("étage", "scenes/塔.ktr", 41)]),
            ),
        ]),
    );
    assert_eq!(field(&direct, "ok"), &true.into());
    assert_eq!(
        field(
            &field(&direct, "items").as_array().unwrap()[0],
            "lineNumber"
        ),
        &4.into()
    );
    host.assert_clean_exit();
}

#[test]
#[cfg_attr(target_arch = "wasm32", ignore = "requires a native child process")]
fn project_collisions_are_reported_at_the_reference_and_local_names_win() {
    let mut host = Host::start();
    let scenes = external_sections(&[("Ending", "one.ktr", 10), ("ending", "two.ktr", 5)]);
    let speakers = shared_speakers(&[
        ("@speaker alice: en=Alice", "one.ktr", 2),
        ("@speaker another: en=Alice", "two.ktr", 6),
    ]);
    let source = "alice: line\n-> Ending";
    let analyzed = exchange(
        &mut host,
        Json::object([
            ("mode", "analyze".into()),
            ("text", source.into()),
            ("externalSections", scenes.clone()),
            ("sharedSpeakers", speakers.clone()),
        ]),
    );
    let speaker = analysis_diagnostic(&analyzed, "ambiguous_speaker");
    assert_eq!(field(speaker, "line"), &1.into());
    assert_eq!(
        field(analysis_diagnostic(&analyzed, "ambiguous_section"), "line"),
        &2.into()
    );
    assert!(analyzed.get("sharedSpeakers").is_none());

    let collided = exchange(
        &mut host,
        Json::object([
            ("text", ": line\n=> Ending".into()),
            ("targetLine", 2.into()),
            ("externalSections", scenes.clone()),
        ]),
    );
    assert_eq!(
        field(field(&collided, "error"), "code"),
        &"ambiguous_section".into()
    );

    let local = exchange(
        &mut host,
        Json::object([
            (
                "text",
                "@speaker alice: en=Local\n-> Ending\n=== Ending ===\n  alice: local".into(),
            ),
            ("targetLine", 4.into()),
            ("entryBlock", "Ending".into()),
            ("locale", "en".into()),
            ("externalSections", scenes),
            ("sharedSpeakers", speakers),
        ]),
    );
    assert_eq!(field(&local, "ok"), &true.into());
    let item = &field(&local, "items").as_array().unwrap()[0];
    assert_eq!(field(item, "lineNumber"), &4.into());
    assert_eq!(field(item, "speakerName"), &"Local".into());
    host.assert_clean_exit();
}

#[test]
#[cfg_attr(target_arch = "wasm32", ignore = "requires a native child process")]
fn flushes_utf8_replies_and_recovers_until_eof() {
    let mut host = Host::start();
    host.write("{\"id\":11,\"text\":\"@defaultLang: zh\\n: 你好😀 .effect(3, enabled=true)\\n  @ja: こんにちは\",\"targetLine\":2,\"secondaryLocale\":\"ja\"}\r\n");
    let reply = host.reply();
    assert_eq!(field(&reply, "id"), &11.into());
    assert_eq!(field(&reply, "ok"), &true.into());
    let first = &field(&reply, "items").as_array().unwrap()[0];
    assert_eq!(field(first, "text"), &"你好😀".into());
    assert_eq!(field(first, "secondaryText"), &"こんにちは".into());
    assert_eq!(field(first, "speakerName"), &Json::Null);
    assert!(first.get("options").is_none());
    let stage = field(&reply, "stage");
    let event = &field(stage, "events").as_array().unwrap()[0];
    assert_eq!(field(event, "positionalArgs"), &Json::Array(vec![3.into()]));
    assert_eq!(field(field(event, "namedArgs"), "enabled"), &true.into());
    assert_eq!(field(event, "atCurrent"), &true.into());

    host.write("{not json\r");
    let reply = host.reply();
    for key in ["id", "stage", "timing"] {
        assert_eq!(field(&reply, key), &Json::Null);
    }
    assert_eq!(field(&reply, "ok"), &false.into());
    assert!(reply.get("items").is_none());

    host.write("{\"id\":12,\"text\":\": 新しい物語\",\"targetLine\":1}\n");
    let reply = host.reply();
    assert_eq!(field(&reply, "id"), &12.into());
    assert_eq!(field(&reply, "ok"), &true.into());
    let items = field(&reply, "items").as_array().unwrap();
    assert_eq!(items.len(), 1);
    assert_eq!(field(&items[0], "text"), &"新しい物語".into());
    assert_eq!(field(&items[0], "secondaryText"), &Json::Null);
    assert_eq!(
        field(field(&reply, "stage"), "events"),
        &Json::Array(Vec::new())
    );

    host.write("{\"id\":13,\"text\":\"=== A ===\\n  : a\\n=== A ===\\n  : b\"}");
    host.close();
    let reply = host.reply();
    assert_eq!(field(&reply, "id"), &13.into());
    assert_eq!(field(&reply, "ok"), &false.into());
    assert_eq!(field(&reply, "items"), &Json::Array(Vec::new()));
    assert_eq!(field(&reply, "stage"), &Json::Null);
    host.assert_clean_exit();
}

#[test]
#[cfg_attr(target_arch = "wasm32", ignore = "requires a native child process")]
fn empty_input_exits_without_a_reply() {
    Host::start().assert_clean_exit();
}

#[test]
#[cfg_attr(target_arch = "wasm32", ignore = "requires a native child process")]
fn reports_structured_preview_diagnostics() {
    let cases = [
        (
            r#"{"text":": hello\n=> 忘れた節","targetLine":1}"#,
            "missing_section",
            2,
            r#"{"target":"忘れた節","action":"call","line":2}"#,
        ),
        (
            r##"{"text":"#.track(歌詞)"}"##,
            "missing_section",
            1,
            r#"{"target":"歌詞","action":"track","line":1}"#,
        ),
        (
            r#"{"text":": hello","entryBlock":"Missing"}"#,
            "missing_section",
            0,
            r#"{"target":"Missing","action":"entry"}"#,
        ),
        (
            r#"{"text":"=== α ===\n  : a\n=== Α ===\n  : b"}"#,
            "duplicate_section",
            3,
            r#"{"target":"Α","line":3,"relatedLine":1}"#,
        ),
        (
            r#"{"text":"=== bad name ===\n  : a"}"#,
            "invalid_section_name",
            1,
            r#"{"target":"bad name","line":1}"#,
        ),
        (
            r#"{"text":"=== ROOT ==="}"#,
            "invalid_section_name",
            1,
            r#"{"target":"ROOT","action":"reserved","line":1}"#,
        ),
        (
            r#"{"text":": hello\n->"}"#,
            "syntax_error",
            2,
            r#"{"line":2}"#,
        ),
    ];
    let mut host = Host::start();
    for (request, code, line, params) in cases {
        host.write(&format!("{request}\n"));
        let reply = host.reply();
        assert_eq!(field(&reply, "ok"), &false.into());
        let diagnostic = field(&reply, "error");
        assert_eq!(field(diagnostic, "code"), &code.into());
        assert_eq!(field(diagnostic, "line"), &line.into());
        assert_eq!(field(diagnostic, "params"), &Json::parse(params).unwrap());
        assert!(!field(diagnostic, "message").as_str().unwrap().is_empty());
    }
    host.assert_clean_exit();
}

#[test]
fn automatic_preview_keeps_untagged_text_and_uses_the_requested_secondary() {
    let source = "@speaker saki: zh=祥子\nsaki: Original\n  @en: Translation";
    let result = run(&PreviewRequest {
        text: source.into(),
        target_line: 2,
        secondary_locale: Some("en".into()),
        ..PreviewRequest::default()
    });
    assert!(result.ok, "{:?}", result.error);
    assert_eq!(result.locale, None);
    assert!(result.has_unlabeled_text);
    assert_eq!(result.languages, ["zh", "en"]);
    let PreviewItem::Line {
        text,
        speaker_name,
        speaker_locale,
        ..
    } = &result.items[0]
    else {
        panic!("expected dialogue");
    };
    assert_eq!(speaker_name.as_deref(), Some("祥子"));
    assert_eq!(speaker_locale.as_deref(), Some("zh"));
    assert_eq!(text.text, "Original");
    assert_eq!(text.requested_locale, None);
    assert_eq!(text.actual_locale, None);
    assert_eq!(text.secondary_text.as_deref(), Some("Translation"));
    assert_eq!(text.secondary_text_locale.as_deref(), Some("en"));
}

#[test]
fn automatic_preview_follows_section_defaults_without_pinning_the_entry_language() {
    let request = PreviewRequest {
        text: "@defaultLang: zh\n=== Hall ===\n  @defaultLang: ja\n  : 原文\n    @zh: 翻译".into(),
        entry_block: Some("Hall".into()),
        target_line: 4,
        secondary_locale: Some("zh".into()),
        ..PreviewRequest::default()
    };
    let result = run(&request);
    assert_eq!(result.locale.as_deref(), Some("zh"));
    assert!(!result.has_unlabeled_text);
    let PreviewItem::Line { text, .. } = &result.items[0] else {
        panic!("expected narration");
    };
    assert_eq!(text.text, "原文");
    assert_eq!(text.requested_locale.as_deref(), Some("ja"));
    assert_eq!(text.secondary_text.as_deref(), Some("翻译"));
    let pinned = run(&PreviewRequest {
        locale: Some("zh".into()),
        ..request
    });
    let PreviewItem::Line { text, .. } = &pinned.items[0] else {
        panic!("expected narration");
    };
    assert_eq!(text.text, "翻译");
    assert_eq!(text.secondary_text, None);
}

#[test]
fn automatic_preview_does_not_label_another_files_original() {
    let source = "@defaultLang: zh\n: Entry\n-> other.ktr#Room";
    let request = Json::object([
        ("text", source.into()),
        ("entryPath", "main.ktr".into()),
        ("targetLine", 2.into()),
        ("extraSteps", 1.into()),
        (
            "projectFiles",
            Json::object([
                ("main.ktr", source.into()),
                (
                    "other.ktr",
                    "=== Room ===\n  : Another file\n    @zh: 翻译".into(),
                ),
            ]),
        ),
    ]);
    let reply = Json::parse(&ktory_core_host::handle_line(&request.stringify())).unwrap();
    assert_eq!(field(&reply, "ok"), &true.into(), "{reply:?}");
    assert_eq!(field(&reply, "hasUnlabeledText"), &true.into());
    assert_eq!(field(&reply, "languages"), &Json::Array(vec!["zh".into()]));
    let line = &field(&reply, "items").as_array().unwrap()[1];
    assert_eq!(field(line, "text"), &"Another file".into());
    assert_eq!(field(line, "actualLocale"), &Json::Null);
    assert_eq!(field(line, "requestedLocale"), &Json::Null);
}

#[test]
fn library_defaults_target_the_first_directive() {
    let result = run(&PreviewRequest {
        text: "#.bg(harbor)\n: Next".into(),
        ..PreviewRequest::default()
    });
    assert!(result.ok);
    assert!(result.items.is_empty());
    assert_eq!(result.stop_line, Some(1));
    let event = &result.stage.unwrap().events[0];
    assert_eq!(event.name, "bg");
    assert!(event.reached && event.at_current);
}

#[test]
fn preview_follows_a_choice_inside_conditionals() {
    let result = run(&PreviewRequest {
        text: concat!(
            "@defaultLang: zh\n",
            ": Opening\n",
            "#if true .scene(open)\n",
            "  #choice\n",
            "    + [Stay]\n",
            "      : Wait\n",
            "    #if true .scene(menu)\n",
            "      + [Visit] .scene(route)\n",
            "        #if true\n",
            "          -> Target\n",
            "    #else .scene(hidden)\n",
            "      + [Hidden]\n",
            "        : Hidden\n",
            "=== Target ===\n",
            "  : Reached .scene(reached)\n",
            "    @ja: 到着\n",
        )
        .into(),
        entry_block: Some("Target".into()),
        target_line: 15,
        ..PreviewRequest::default()
    });
    assert!(result.ok, "{:?}", result.error);
    assert!(matches!(
        result.items.get(result.current_index as usize),
        Some(PreviewItem::Line {
            line_number: 15,
            ..
        })
    ));
    assert_eq!(result.languages, ["zh", "ja"]);
    let events = result.stage.unwrap().events;
    let reached = events
        .iter()
        .filter(|event| event.reached)
        .map(|event| event.line_number)
        .collect::<Vec<_>>();
    // The prior conditional and gated option must survive entry-path replay.
    assert_eq!(reached, [3, 7, 8, 15]);
    assert!(events.iter().all(|event| event.line_number != 11));
}

#[test]
fn continuation_returns_to_the_pending_loop_choice() {
    let text = "#choice.loop\n  + [Read]\n    : Read once\n: After".to_owned();
    let result = run(&PreviewRequest {
        text: text.clone(),
        target_line: 3,
        choice_path: vec![2],
        ..PreviewRequest::default()
    });
    assert!(result.ok);
    assert_eq!(result.items.len(), 2);
    assert_eq!(result.current_index, 1);
    assert!(matches!(result.items[1], PreviewItem::Line { .. }));
    let result = run(&PreviewRequest {
        text,
        target_line: 3,
        choice_path: vec![2],
        extra_steps: 1,
        ..PreviewRequest::default()
    });
    assert_eq!(result.items.len(), 3);
    assert_eq!(result.current_index, 2);
    assert!(matches!(
        result.items[2],
        PreviewItem::Choice {
            pending: true,
            is_loop: true,
            ..
        }
    ));
    assert!(result.timing.is_none());
}
