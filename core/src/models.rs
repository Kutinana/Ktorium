use std::collections::BTreeMap;

use ktory_core::ast::{Script, Tag, TagId, TagValue};
use ktory_core::dotnet::format_f64;
use ktory_core::{DiagnosticCode, DiagnosticParams, ProjectContext, SyntaxError, json::Json};

#[derive(Clone, Debug)]
pub struct PreviewRequest {
    pub id: Option<i64>,
    pub text: String,
    pub project: ProjectContext,
    pub project_files: Json,
    pub entry_path: Option<String>,
    pub project_entry: bool,
    pub entry_block: Option<String>,
    pub target_line: i32,
    pub choice_path: Vec<i32>,
    pub locale: Option<String>,
    pub secondary_locale: Option<String>,
    pub extra_steps: i32,
    pub variables: BTreeMap<String, bool>,
    pub unknown_condition_mode: Option<bool>,
}

impl Default for PreviewRequest {
    fn default() -> Self {
        Self {
            id: None,
            text: String::new(),
            project: ProjectContext::default(),
            project_files: Json::Null,
            entry_path: None,
            project_entry: false,
            entry_block: None,
            target_line: 1,
            choice_path: Vec::new(),
            locale: None,
            secondary_locale: None,
            extra_steps: 0,
            variables: BTreeMap::new(),
            unknown_condition_mode: None,
        }
    }
}

#[derive(Debug)]
pub struct PreviewResult {
    pub id: Option<i64>,
    pub ok: bool,
    pub items: Vec<PreviewItem>,
    pub current_index: i32,
    pub stop_line: Option<u32>,
    pub timing: Option<PreviewTiming>,
    pub ended: bool,
    pub step_limit_hit: bool,
    pub languages: Vec<String>,
    pub has_unlabeled_text: bool,
    pub conditions: Vec<String>,
    pub locale: Option<String>,
    pub secondary_locale: Option<String>,
    pub error: Option<PreviewError>,
    pub stage: Option<PreviewStage>,
}

pub(crate) fn tag_value(value: &TagValue) -> Json {
    match value {
        TagValue::String(text) => text.as_str().into(),
        TagValue::Bool(flag) => (*flag).into(),
        TagValue::Integer(integer) => (*integer).into(),
        TagValue::Number(number) if number.is_finite() => float(*number),
        TagValue::Number(number) => format_f64(*number).into(),
        TagValue::Parameterized(v) => argument_object(&v.name, &v.positional_args, &v.named_args),
    }
}

fn argument_object(name: &str, positional: &[TagValue], named: &[(String, TagValue)]) -> Json {
    Json::object([
        ("name", name.into()),
        (
            "positionalArgs",
            Json::Array(positional.iter().map(tag_value).collect()),
        ),
        (
            "namedArgs",
            Json::Object(
                named
                    .iter()
                    .map(|(k, v)| (k.clone(), tag_value(v)))
                    .collect(),
            ),
        ),
    ])
}

// Entry reads only the two visual defaults in this file's scope.
#[derive(Default)]
pub(crate) struct SpeakerDefaults {
    pub portrait: Option<Json>,
    pub expression: Option<String>,
}

pub(crate) fn speaker_defaults(script: &Script, id: TagId) -> SpeakerDefaults {
    let tag = &script[id];
    if !tag.name.eq_ignore_ascii_case("portraitEnter") {
        return SpeakerDefaults::default();
    }
    let Some(TagValue::String(name)) = tag
        .positional_args
        .first()
        .or_else(|| ktory_core::ast::get_ci(&tag.named_args, "speaker"))
    else {
        return SpeakerDefaults::default();
    };
    let Some(speaker) = script
        .speaker_for_tag(id, name)
        .filter(|s| s.id.as_deref() == Some(name.as_str()))
    else {
        return SpeakerDefaults::default();
    };
    let defaults = speaker.default_tags.iter().map(|&id| &script[id]);
    SpeakerDefaults {
        portrait: defaults
            .clone()
            .find(|t| t.name.eq_ignore_ascii_case("portrait"))
            .map(|t| argument_object(&t.name, &t.positional_args, &t.named_args)),
        expression: defaults
            .rev()
            .find_map(|t| default_expression(t, name))
            .map(str::to_owned),
    }
}

// The last expression addressed to the declaring speaker is its own default.
fn default_expression<'a>(tag: &'a Tag, speaker: &str) -> Option<&'a str> {
    if !tag.name.eq_ignore_ascii_case("expression")
        || !tag.duplicate_named_args.is_empty()
        || tag.positional_args.len() > 2
    {
        return None;
    }
    let mut id = tag.positional_args.first();
    let mut target = tag.positional_args.get(1);
    for (k, v) in &tag.named_args {
        if k.eq_ignore_ascii_case("id") && id.is_none() {
            id = Some(v);
        } else if k.eq_ignore_ascii_case("speaker") && target.is_none() {
            target = Some(v);
        } else {
            return None;
        }
    }
    if target.is_some_and(|s| !matches!(s, TagValue::String(name) if name == speaker)) {
        return None;
    }
    match id? {
        TagValue::String(value) if !value.trim().is_empty() => Some(value),
        _ => None,
    }
}

impl PreviewResult {
    pub(crate) fn failed(id: Option<i64>, error: PreviewError) -> Self {
        Self {
            id,
            ok: false,
            items: Vec::new(),
            current_index: -1,
            stop_line: None,
            timing: None,
            ended: false,
            step_limit_hit: false,
            languages: Vec::new(),
            has_unlabeled_text: false,
            conditions: Vec::new(),
            locale: None,
            secondary_locale: None,
            error: Some(error),
            stage: None,
        }
    }
}

#[derive(Debug)]
pub struct PreviewTiming {
    pub kind: &'static str,
    pub minimum_hold: f64,
    pub auto_advance: Option<f64>,
    pub reading: Option<f64>,
}

#[derive(Clone, Debug)]
pub struct PreviewError {
    pub line: u32,
    pub column: u32,
    pub message: String,
    pub code: DiagnosticCode,
    pub params: DiagnosticParams,
}

impl PreviewError {
    pub(crate) fn unlocated(message: impl Into<String>) -> Self {
        Self {
            line: 0,
            column: 0,
            message: message.into(),
            code: DiagnosticCode::RequestError,
            params: DiagnosticParams::default(),
        }
    }
}

impl From<SyntaxError> for PreviewError {
    fn from(error: SyntaxError) -> Self {
        Self {
            line: error.line,
            column: error.column,
            message: error.full_message(),
            code: error.code,
            params: error.params,
        }
    }
}

#[derive(Debug)]
pub struct PreviewStage {
    pub events: Vec<PreviewStageEvent>,
}

#[derive(Debug)]
pub struct PreviewStageEvent {
    pub beat: i32,
    pub kind: &'static str,
    pub line_number: u32,
    pub lane: Option<String>,
    pub name: String,
    pub positional_args: Vec<Json>,
    pub named_args: Vec<(String, Json)>,
    pub speaker_portrait: Option<Json>,
    pub speaker_expression: Option<String>,
    pub item_index: Option<i32>,
    pub after_item: i32,
    pub reached: bool,
    pub at_current: bool,
}

#[derive(Debug)]
pub enum PreviewItem {
    Line {
        line_number: u32,
        speaker_id: Option<String>,
        speaker_name: Option<String>,
        speaker_locale: Option<String>,
        text: PreviewText,
    },
    Choice {
        line_number: u32,
        pending: bool,
        is_loop: bool,
        loop_limit: Option<i32>,
        options: Vec<PreviewOption>,
    },
}

#[derive(Debug)]
pub struct PreviewOption {
    pub line_number: u32,
    pub text: PreviewText,
    pub chosen: bool,
    pub can_select: bool,
}

#[derive(Debug)]
pub struct PreviewText {
    pub text: String,
    pub actual_locale: Option<String>,
    pub requested_locale: Option<String>,
    pub secondary_text: Option<String>,
    pub secondary_text_locale: Option<String>,
}

fn nullable<T>(value: Option<T>, convert: impl FnOnce(T) -> Json) -> Json {
    value.map_or(Json::Null, convert)
}

pub(crate) fn float(value: f64) -> Json {
    debug_assert!(value.is_finite());
    let abs = value.abs();
    let text = if abs == 0.0 || (1e-4..1e16).contains(&abs) {
        value.to_string()
    } else {
        format!("{value:e}")
    };
    Json::Number(text)
}

impl PreviewResult {
    pub(crate) fn into_json(self) -> Result<Json, &'static str> {
        let timing = self.timing.map(PreviewTiming::into_json).transpose()?;
        Ok(Json::object([
            ("id", nullable(self.id, Json::from)),
            ("ok", self.ok.into()),
            (
                "items",
                Json::Array(self.items.into_iter().map(PreviewItem::into_json).collect()),
            ),
            ("currentIndex", self.current_index.into()),
            ("stopLine", nullable(self.stop_line, Json::from)),
            ("timing", timing.unwrap_or(Json::Null)),
            ("ended", self.ended.into()),
            ("stepLimitHit", self.step_limit_hit.into()),
            (
                "languages",
                Json::Array(self.languages.into_iter().map(Json::from).collect()),
            ),
            ("hasUnlabeledText", self.has_unlabeled_text.into()),
            (
                "conditions",
                Json::Array(self.conditions.into_iter().map(Json::from).collect()),
            ),
            ("locale", nullable(self.locale, Json::from)),
            (
                "secondaryLocale",
                nullable(self.secondary_locale, Json::from),
            ),
            ("error", nullable(self.error, PreviewError::into_json)),
            (
                "stage",
                nullable(self.stage, |stage| {
                    Json::object([(
                        "events",
                        Json::Array(
                            stage
                                .events
                                .into_iter()
                                .map(PreviewStageEvent::into_json)
                                .collect(),
                        ),
                    )])
                }),
            ),
        ]))
    }
}

impl PreviewTiming {
    fn into_json(self) -> Result<Json, &'static str> {
        if [Some(self.minimum_hold), self.auto_advance, self.reading]
            .into_iter()
            .flatten()
            .any(|n| !n.is_finite())
        {
            return Err("Timing values must be finite numbers.");
        }
        Ok(Json::object([
            ("kind", self.kind.into()),
            ("minimumHold", float(self.minimum_hold)),
            ("autoAdvance", nullable(self.auto_advance, float)),
            ("reading", nullable(self.reading, float)),
        ]))
    }
}

impl PreviewError {
    pub(crate) fn into_json(self) -> Json {
        Json::object([
            ("line", self.line.into()),
            ("column", self.column.into()),
            ("message", self.message.into()),
            ("code", self.code.as_str().into()),
            ("params", self.params.dump()),
        ])
    }
}

impl PreviewStageEvent {
    fn into_json(self) -> Json {
        let mut fields = ObjectFields::new([
            ("beat", self.beat.into()),
            ("kind", self.kind.into()),
            ("lineNumber", self.line_number.into()),
            ("lane", nullable(self.lane, Json::from)),
            ("name", self.name.into()),
            ("positionalArgs", Json::Array(self.positional_args)),
            ("namedArgs", Json::Object(self.named_args)),
            ("itemIndex", nullable(self.item_index, Json::from)),
            ("afterItem", self.after_item.into()),
            ("reached", self.reached.into()),
            ("atCurrent", self.at_current.into()),
        ]);
        fields.optional("speakerPortrait", self.speaker_portrait);
        fields.optional("speakerExpression", self.speaker_expression);
        fields.finish()
    }
}

impl PreviewItem {
    fn into_json(self) -> Json {
        match self {
            Self::Line {
                line_number,
                speaker_id,
                speaker_name,
                speaker_locale,
                text,
            } => {
                let mut fields = ObjectFields::new([
                    ("kind", "line".into()),
                    ("lineNumber", line_number.into()),
                    ("speakerId", nullable(speaker_id, Json::from)),
                    ("speakerName", nullable(speaker_name, Json::from)),
                    ("speakerLocale", nullable(speaker_locale, Json::from)),
                    ("text", text.text.into()),
                    ("actualLocale", nullable(text.actual_locale, Json::from)),
                    (
                        "requestedLocale",
                        nullable(text.requested_locale, Json::from),
                    ),
                    ("secondaryText", nullable(text.secondary_text, Json::from)),
                ]);
                fields.optional("secondaryTextLocale", text.secondary_text_locale);
                fields.finish()
            }
            Self::Choice {
                line_number,
                pending,
                is_loop,
                loop_limit,
                options,
            } => {
                let mut fields = ObjectFields::new([
                    ("kind", "choice".into()),
                    ("lineNumber", line_number.into()),
                    ("pending", pending.into()),
                ]);
                if is_loop {
                    fields.add("loop", true);
                }
                fields.optional("loopLimit", loop_limit);
                fields.add(
                    "options",
                    Json::Array(options.into_iter().map(PreviewOption::into_json).collect()),
                );
                fields.finish()
            }
        }
    }
}

impl PreviewOption {
    fn into_json(self) -> Json {
        Json::object([
            ("lineNumber", self.line_number.into()),
            ("text", self.text.text.into()),
            ("chosen", self.chosen.into()),
            ("canSelect", self.can_select.into()),
            (
                "actualLocale",
                nullable(self.text.actual_locale, Json::from),
            ),
            (
                "requestedLocale",
                nullable(self.text.requested_locale, Json::from),
            ),
            (
                "secondaryText",
                nullable(self.text.secondary_text, Json::from),
            ),
            (
                "secondaryTextLocale",
                nullable(self.text.secondary_text_locale, Json::from),
            ),
        ])
    }
}

struct ObjectFields(Vec<(String, Json)>);

impl ObjectFields {
    fn new<const N: usize>(fields: [(&str, Json); N]) -> Self {
        Self(
            fields
                .into_iter()
                .map(|(key, value)| (key.into(), value))
                .collect(),
        )
    }

    fn add(&mut self, name: &str, value: impl Into<Json>) {
        self.0.push((name.into(), value.into()));
    }

    fn optional(&mut self, name: &str, value: Option<impl Into<Json>>) {
        if let Some(value) = value {
            self.add(name, value);
        }
    }

    fn finish(self) -> Json {
        Json::Object(self.0)
    }
}
