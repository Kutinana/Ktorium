use ktory_core::ast::{FlowType, StepKind, TagValue, get_ci};
use ktory_core::json::Json;
use ktory_core::{ProjectContext, analyze_with_project, parse};

use crate::models::tag_value;

fn issue(line: u32, message: impl Into<String>) -> Json {
    Json::object([("line", line.into()), ("message", message.into().into())])
}

pub(super) fn analyze(source: &str, project: &ProjectContext) -> Json {
    let source = source.strip_prefix('\u{feff}').unwrap_or(source);
    let diagnostics = analyze_with_project(source, project, false);
    let mut issues = Vec::new();
    if let Some(Json::Array(values)) = diagnostics.get("diagnostics") {
        for value in values {
            if matches!(value.get("severity"), Some(Json::Number(n)) if n == "1")
                || matches!(value.get("code"), Some(n) if n.as_str() == Some("external_section"))
            {
                issues.push(value.clone());
            }
        }
    }
    let script = match parse(source) {
        Ok(script) if issues.is_empty() => script,
        Ok(_) => return failed(issues),
        Err(error) => {
            if issues.is_empty() {
                issues.push(issue(error.line, error.message));
            }
            return failed(issues);
        }
    };

    let project_script = (!project.is_empty())
        .then(|| project.parse(source).ok())
        .flatten();
    analyze_script(script, project_script.as_ref(), None, false)
}

pub(super) fn analyze_script(
    script: ktory_core::Script,
    project_script: Option<&ktory_core::Script>,
    declarations: Option<&ktory_core::Script>,
    linked: bool,
) -> Json {
    let mut issues = Vec::new();
    let mut languages = Vec::new();
    let mut add_language = |value: &str| {
        if !value.is_empty()
            && !value.eq_ignore_ascii_case("off")
            && !languages
                .iter()
                .any(|lang: &String| lang.eq_ignore_ascii_case(value))
        {
            languages.push(value.to_owned());
        }
    };
    for block in &script.blocks {
        for value in [
            &block.languages.default_language,
            &block.languages.primary_language,
            &block.languages.secondary_language,
        ]
        .into_iter()
        .flatten()
        {
            add_language(value);
        }
    }
    for speaker in &script.speakers {
        for (locale, _) in &speaker.display_names {
            add_language(locale);
        }
    }
    for item in &script.items {
        for (locale, _) in &item.label_variants {
            add_language(locale);
        }
    }
    let mut uses_music_clock = false;
    for step in &script.steps {
        match &step.kind {
            StepKind::Text {
                speaker: Some(speaker),
                text_variants,
                ..
            } => {
                for (locale, _) in text_variants {
                    add_language(locale);
                }
                if get_ci(&script.speakers_by_alias, speaker).is_none()
                    && project_script.as_ref().is_some_and(|with_project| {
                        get_ci(&with_project.speakers_by_alias, speaker).is_some()
                    })
                {
                    issues.push(issue(step.line_number, format!(
                        "Speaker '{speaker}' is declared in another manuscript. Copy its declaration into the exported script."
                    )));
                }
            }
            StepKind::Text { text_variants, .. } => {
                for (locale, _) in text_variants {
                    add_language(locale);
                }
            }
            StepKind::Conditional { branches } => {
                for branch in branches {
                    if let Some(expression) = branch.expression.as_deref() {
                        let condition = expression.trim().to_ascii_lowercase();
                        if !matches!(condition.as_str(), "" | "true" | "1" | "false" | "0") {
                            issues.push(issue(
                                branch.line_number,
                                format!("This condition needs a host evaluator: {expression}"),
                            ));
                        }
                    }
                }
            }
            StepKind::Flow {
                flow_type: FlowType::Jump | FlowType::Call,
                target_label: Some(target),
            } if !linked
                && !script
                    .blocks
                    .iter()
                    .any(|block| ktory_core::ast::eq_ci(&block.label, target)) =>
            {
                issues.push(issue(
                    step.line_number,
                    format!("Section '{target}' must be in the exported script."),
                ));
            }
            _ => {}
        }
    }
    let tags = script
        .tags
        .iter()
        .enumerate()
        .map(|(index, tag)| {
            let id = ktory_core::ast::TagId(index as u32);
            (
                tag,
                script.tag_file_path(id),
                crate::models::speaker_defaults(&script, id),
            )
        })
        .chain(declarations.into_iter().flat_map(|file| {
            file.tags.iter().map(|tag| {
                (
                    tag,
                    Some("_project.ktr"),
                    crate::models::SpeakerDefaults::default(),
                )
            })
        }))
        .map(|(tag, path, defaults)| {
            if tag.name.eq_ignore_ascii_case("clock")
                && let Some(TagValue::String(source)) = get_ci(&tag.named_args, "source")
            {
                if source == "music.position" {
                    uses_music_clock = true;
                } else if !source.is_empty() {
                    issues.push(issue(
                        tag.source_range.0,
                        format!("Unsupported external clock: {source}"),
                    ));
                }
            }
            let mut fields = Json::object([
                ("filePath", path.map_or(Json::Null, Json::from)),
                ("name", tag.name.as_str().into()),
                ("lineNumber", tag.source_range.0.into()),
                (
                    "positionalArgs",
                    Json::Array(tag.positional_args.iter().map(tag_value).collect()),
                ),
                (
                    "namedArgs",
                    Json::Object(
                        tag.named_args
                            .iter()
                            .map(|(name, value)| (name.clone(), tag_value(value)))
                            .collect(),
                    ),
                ),
            ]);
            if let (Some(default), Json::Object(obj)) = (defaults.portrait, &mut fields) {
                obj.push(("speakerPortrait".into(), default));
            }
            if let (Some(expression), Json::Object(obj)) = (defaults.expression, &mut fields) {
                obj.push(("speakerExpression".into(), expression.into()));
            }
            fields
        })
        .collect();
    if !issues.is_empty() {
        return failed(issues);
    }
    let sections = script
        .blocks
        .iter()
        .enumerate()
        .filter(|(_, block)| !block.is_root || linked)
        .map(|(_index, block)| {
            let section = Json::object([
                ("name", block.label.as_str().into()),
                ("startLine", block.start_line_number.into()),
                ("endLine", block.end_line_number.into()),
            ]);
            if let (Json::Object(fields), Some(path)) = (
                &section,
                script.block_file_path(ktory_core::ast::BlockId(_index as u32)),
            ) {
                let mut fields = fields.clone();
                fields.push(("filePath".into(), path.into()));
                return Json::Object(fields);
            }
            section
        })
        .collect();
    Json::object([
        ("ok", true.into()),
        (
            "export",
            Json::object([
                ("tags", Json::Array(tags)),
                (
                    "locales",
                    Json::Array(languages.into_iter().map(Json::from).collect()),
                ),
                (
                    "defaultLocale",
                    script.default_lang.map_or(Json::Null, Json::from),
                ),
                ("usesMusicClock", uses_music_clock.into()),
                ("sections", Json::Array(sections)),
            ]),
        ),
    ])
}

fn failed(issues: Vec<Json>) -> Json {
    Json::object([("ok", false.into()), ("diagnostics", Json::Array(issues))])
}
