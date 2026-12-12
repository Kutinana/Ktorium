use ktory_core::ast::{BlockId, Script, StepId, TagId};
use ktory_core::json::Json;
use ktory_core::{ProjectBundle, analyze_with_project};

use crate::{PreviewError, PreviewRequest, PreviewResult};

fn compile(
    request: &PreviewRequest,
    export: bool,
) -> Result<(ProjectBundle, Script), PreviewError> {
    let bundle =
        ProjectBundle::from_json(&request.project_files).map_err(PreviewError::unlocated)?;
    let current = request.entry_path.as_deref().unwrap_or("main.ktr");
    let use_project_entry = export && request.project_entry || current == "_project.ktr";
    let explicit_entry = if use_project_entry {
        let entry = bundle.default_entry(current).map_err(PreviewError::from)?;
        if entry == current && current != "_project.ktr" && !bundle.files.contains_key("main.ktr") {
            Some(entry)
        } else {
            None
        }
    } else {
        Some(current.to_owned())
    };
    let file = bundle
        .compile(
            explicit_entry.as_deref(),
            if export {
                request.entry_block.as_deref()
            } else {
                None
            },
        )
        .map_err(PreviewError::from)?;
    Ok((bundle, file))
}

pub(super) fn analysis_reply(request: &PreviewRequest) -> Json {
    let current = request.entry_path.as_deref().unwrap_or("main.ktr");
    let inspected = match ProjectBundle::from_json(&request.project_files) {
        Ok(bundle) => bundle.inspect(current),
        Err(error) => {
            return Json::object([
                ("ok", false.into()),
                ("error", PreviewError::unlocated(error).into_json()),
            ]);
        }
    };
    let Json::Object(mut fields) = analyze_with_project(&request.text, &request.project, false)
    else {
        unreachable!("analysis is an object");
    };
    for (key, value) in &mut fields {
        match key.as_str() {
            "languages" => *key = "languageDeclarations".into(),
            "diagnostics" => {
                let Json::Array(base) = value else { continue };
                base.retain(|item| {
                    !matches!(item.get("severity"), Some(Json::Number(n)) if n == "1")
                        && item.get("code").and_then(Json::as_str) != Some("external_section")
                });
                if current == "_project.ktr" {
                    base.clear();
                }
                for issue in inspected
                    .get("diagnostics")
                    .and_then(Json::as_array)
                    .unwrap_or_default()
                {
                    if let Json::Object(mut entries) = issue.clone() {
                        entries.push((
                            "params".into(),
                            Json::object([(
                                "path",
                                issue.get("filePath").cloned().unwrap_or(Json::Null),
                            )]),
                        ));
                        base.push(Json::Object(entries));
                    }
                }
            }
            _ => {}
        }
    }
    fields.extend([
        ("id".into(), request.id.map_or(Json::Null, Json::from)),
        ("ok".into(), true.into()),
        (
            "projectDefinitions".into(),
            inspected.get("definitions").cloned().unwrap_or(Json::Null),
        ),
        (
            "projectFiles".into(),
            inspected.get("files").cloned().unwrap_or(Json::Null),
        ),
    ]);
    Json::Object(fields)
}

pub(super) fn export(request: &PreviewRequest) -> Json {
    let (bundle, file) = match compile(request, true) {
        Ok(value) => value,
        Err(error) => {
            return Json::object([
                ("ok", false.into()),
                ("diagnostics", Json::Array(vec![error.into_json()])),
            ]);
        }
    };
    let project = file.project.as_ref().expect("compiled project");
    let paths = Json::Array(project.paths().map(Json::from).collect());
    let entry = Json::from(project.entry_path());
    let block = &file[project.entry()];
    let entry_block = if block.is_root {
        Json::Null
    } else {
        block.label.as_str().into()
    };
    let titles = Json::Object(
        project
            .title
            .iter()
            .map(|(locale, title)| (locale.clone(), title.as_str().into()))
            .collect(),
    );
    let declarations = bundle.declarations().ok().flatten();
    let mut analysis = crate::web_export::analyze_script(file, None, declarations.as_ref(), true);
    if let Json::Object(fields) = &mut analysis
        && let Some((_, Json::Object(details))) =
            fields.iter_mut().find(|(name, _)| name == "export")
    {
        details.extend([
            ("files".into(), paths),
            ("entryPath".into(), entry),
            ("entryBlock".into(), entry_block),
            ("titles".into(), titles),
        ]);
    }
    analysis
}

pub(super) fn preview(request: &PreviewRequest) -> Result<Json, &'static str> {
    let (bundle, mut file) = match compile(request, false) {
        Ok(value) => value,
        Err(error) => return PreviewResult::failed(request.id, error).into_json(),
    };
    // The caret preview indexes source lines directly. Give each source file
    // a disjoint line range for its replay and restore source coordinates on
    // the response. Choice inputs keep their replay address separately.
    let coordinates = FileLines::new(&bundle, &file);
    coordinates.place(&mut file);
    let result = crate::engine::run_script(request, file)
        .unwrap_or_else(|error| PreviewResult::failed(request.id, error));
    let mut json = result.into_json()?;
    coordinates.restore(&mut json);
    Ok(json)
}

struct FileLines(Vec<(u32, u32, String)>);

impl FileLines {
    fn new(bundle: &ProjectBundle, file: &Script) -> Self {
        let mut end = 0;
        Self(
            file.project
                .as_ref()
                .expect("compiled project")
                .paths()
                .filter(|path| *path != "_project.ktr")
                .map(|path| {
                    let start = end;
                    end += bundle.files[path].lines().count() as u32 + 2;
                    (start, end, path.to_owned())
                })
                .collect(),
        )
    }

    fn shift(&self, path: Option<&str>) -> u32 {
        self.0
            .iter()
            .find(|(_, _, file)| Some(file.as_str()) == path)
            .map_or(0, |(start, _, _)| *start)
    }

    fn place(&self, file: &mut Script) {
        for index in 0..file.blocks.len() {
            let shift = self.shift(file.block_file_path(BlockId(index as u32)));
            let block = &mut file.blocks[index];
            block.start_line_number += shift;
            block.end_line_number += shift;
        }
        for index in 0..file.steps.len() {
            let shift = self.shift(file.step_file_path(StepId(index as u32)));
            let step = &mut file.steps[index];
            step.line_number += shift;
            for branch in match &mut step.kind {
                ktory_core::ast::StepKind::Conditional { branches } => branches.as_mut_slice(),
                _ => &mut [],
            } {
                branch.line_number += shift;
            }
        }
        for index in 0..file.items.len() {
            let shift = self.shift(
                file.items[index]
                    .section
                    .and_then(|block| file.block_file_path(block)),
            );
            file.items[index].line_number += shift;
        }
        for index in 0..file.tags.len() {
            let shift = self.shift(file.tag_file_path(TagId(index as u32)));
            let tag = &mut file.tags[index];
            if tag.source_range.0 != 0 {
                tag.source_range.0 += shift;
                tag.source_range.2 += shift;
            }
        }
    }

    fn restore(&self, value: &mut Json) {
        if let Json::Object(fields) = value {
            let mut source = None;
            for (key, value) in fields.iter_mut() {
                if matches!(key.as_str(), "lineNumber" | "stopLine" | "line") {
                    let Json::Number(number) = value else {
                        continue;
                    };
                    let Ok(line) = number.parse::<u32>() else {
                        continue;
                    };
                    if let Some((start, _, path)) = self
                        .0
                        .iter()
                        .find(|(start, end, _)| *start < line && line < *end)
                    {
                        *value = (line - start).into();
                        source = Some((path, line));
                    }
                } else {
                    self.restore(value);
                }
            }
            if let Some((path, replay_line)) = source {
                fields.push(("filePath".into(), path.as_str().into()));
                fields.push(("playbackLine".into(), replay_line.into()));
            }
        } else if let Json::Array(values) = value {
            for value in values {
                self.restore(value);
            }
        }
    }
}
