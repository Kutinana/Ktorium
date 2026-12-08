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
