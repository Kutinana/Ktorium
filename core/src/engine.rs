use std::collections::{BTreeSet, HashMap, HashSet};

use ktory_core::ast::{
    BlockId, FlowType, ItemId, Script, StepId, StepKind, Tag, TagId, TagValue, builtin_tag, eq_ci,
    get_ci,
};
use ktory_core::dotnet::format_f64;
use ktory_core::json::Json;
use ktory_core::runtime::{
    ChoiceOption, ChoicePayload, ExecutionStatus, ExecutionTrace, LocalizedTextOutput,
    OperationResult, PresentationController, RuntimeError, RuntimeErrorKind, StepType, StoryOutput,
    StoryOutputKind, TextPayload, TraceKind, TurnDelivery, TurnDeliveryKind, TurnResult,
    UnknownConditionMode,
};
use ktory_core::{DiagnosticAction, DiagnosticCode, ProjectContext, Sequencer, parse};

use crate::models::{
    PreviewError, PreviewItem, PreviewOption, PreviewRequest, PreviewResult, PreviewStage,
    PreviewStageEvent, PreviewText, PreviewTiming, float,
};

const STEP_LIMIT: i32 = 2000;
const ENTRY_ATTEMPT_LIMIT: usize = 8;
const ENTRY_DEPTH_LIMIT: usize = 4;

pub(crate) struct CachedScript {
    sequencer: Sequencer,
    index: ScriptIndex,
    line_count: usize,
    project: ProjectContext,
    variables_dirty: bool,
}

impl CachedScript {
    pub(crate) fn compile(text: &str, project: ProjectContext) -> Result<Self, PreviewError> {
        let file = project.parse(text).map_err(PreviewError::from)?;
        let index = ScriptIndex::new(&file);
        let line_count = text.split('\n').count();
        let mut sequencer = Sequencer::new(file);
        sequencer.condition_mode = UnknownConditionMode::TreatUnknownAsTrue;
        sequencer.max_instruction_budget_per_advance = STEP_LIMIT;
        sequencer.max_instruction_budget_per_batch = STEP_LIMIT;
        Ok(Self {
            sequencer,
            index,
            line_count,
            project,
            variables_dirty: false,
        })
    }

    pub(crate) fn run(&mut self, request: &PreviewRequest) -> PreviewResult {
        if self.variables_dirty {
            let mut sequencer = Sequencer::new(self.sequencer.script().clone());
            sequencer.max_instruction_budget_per_advance = STEP_LIMIT;
            sequencer.max_instruction_budget_per_batch = STEP_LIMIT;
            self.sequencer = sequencer;
            self.variables_dirty = false;
        }
        configure_sequencer(&mut self.sequencer, request);
        if !request.variables.is_empty() {
            self.variables_dirty = true;
        }
        run_prepared(
            &mut self.sequencer,
            &self.index,
            self.line_count,
            &self.project,
            request,
        )
        .unwrap_or_else(|error| PreviewResult::failed(request.id, error))
    }
}

pub fn run(request: &PreviewRequest) -> PreviewResult {
    run_preview(request).unwrap_or_else(|error| PreviewResult::failed(request.id, error))
}

fn run_preview(request: &PreviewRequest) -> Result<PreviewResult, PreviewError> {
    let file = request
        .project
        .parse(&request.text)
        .map_err(PreviewError::from)?;
    run_script(request, file)
}

fn configure_sequencer(sequencer: &mut Sequencer, request: &PreviewRequest) {
    sequencer.condition_mode = match request.unknown_condition_mode {
        Some(false) => UnknownConditionMode::TreatUnknownAsFalse,
        Some(true) | None => UnknownConditionMode::TreatUnknownAsTrue,
    };
    for (name, &value) in &request.variables {
        let _ = sequencer.set_variable(name, value);
    }
}

pub(crate) fn run_script(
    request: &PreviewRequest,
    file: Script,
) -> Result<PreviewResult, PreviewError> {
    let index = ScriptIndex::new(&file);
    let line_count = request.text.split('\n').count();
    let mut sequencer = Sequencer::new(file);
    sequencer.max_instruction_budget_per_advance = STEP_LIMIT;
    sequencer.max_instruction_budget_per_batch = STEP_LIMIT;
    configure_sequencer(&mut sequencer, request);
    run_prepared(
        &mut sequencer,
        &index,
        line_count,
        &request.project,
        request,
    )
}

fn run_prepared(
    sequencer: &mut Sequencer,
    index: &ScriptIndex,
    line_count: usize,
    project: &ProjectContext,
    request: &PreviewRequest,
) -> Result<PreviewResult, PreviewError> {
    let target = index.target_line(sequencer.script(), line_count, request);
    let mut root = Execution::new(
        sequencer,
        index,
        project,
        request,
        target,
        request.choice_path.clone(),
        false,
    )
    .execute(None, false, false)?;
    if root.entry_found {
        return Ok(root.result);
    }

    let entry = request
        .entry_block
        .as_deref()
        .expect("only a section can be missed");
    for mut path in index.entry_paths(sequencer.script(), entry) {
        path.extend(&request.choice_path);
        let attempt = Execution::new(sequencer, index, project, request, target, path, false)
            .execute(None, true, false)?;
        if attempt.entry_found {
            return Ok(attempt.result);
        }
    }

    let mut fallback = Execution::new(
        sequencer,
        index,
        project,
        request,
        target,
        request.choice_path.clone(),
        true,
    )
    .execute(Some(entry), false, root.result.step_limit_hit)?
    .result;
    let mut shared = root.result.stage.take().unwrap().events;
    shared.truncate(root.events_before_choice);
    let beat_offset = shared
        .iter()
        .map(|event| event.beat)
        .max()
        .map_or(0, |beat| beat + 1);
    shared.extend(
        fallback
            .stage
            .take()
            .unwrap()
            .events
            .into_iter()
            .map(|mut event| {
                event.beat += beat_offset;
                event
            }),
    );
    fallback.stage = Some(PreviewStage { events: shared });
    fallback.step_limit_hit |= root.result.step_limit_hit;
    Ok(fallback)
}

fn indexed_target(file: &Script, _step: StepId, target: &str) -> Option<BlockId> {
    if let Some(origin) = file.step_file_path(_step) {
        return file.find_project_target(origin, target);
    }
    file.find_block(target)
}

#[derive(Default)]
struct ScriptIndex {
    owners: HashMap<u32, BlockId>,
    options: HashMap<u32, ItemId>,
    directive_lines: HashSet<u32>,
    conditional_tag_lines: HashSet<u32>,
    loop_limits: HashMap<u32, i32>,
    tracks: HashMap<u32, Vec<TrackDeclaration>>,
    entry_sites: Vec<EntrySite>,
    lines_by_block: HashMap<BlockId, BTreeSet<i32>>,
    control_stops: HashMap<i32, i32>,
    languages: Vec<String>,
    has_unlabeled_text: bool,
    conditions: Vec<String>,
}

struct TrackDeclaration {
    trace: String,
    source: String,
    name: Option<String>,
}

struct EntrySite {
    caller: BlockId,
    target: BlockId,
    line: u32,
    options: Vec<i32>,
}

impl ScriptIndex {
    fn new(file: &Script) -> Self {
        let mut index = Self::default();
        let mut locales = file
            .speakers
            .iter()
            .map(|speaker| {
                (
                    speaker.line_number,
                    speaker
                        .display_names
                        .iter()
                        .map(|(key, _)| key.as_str())
                        .collect::<Vec<_>>(),
                )
            })
            .collect::<Vec<_>>();
        for (number, block) in file.blocks.iter().enumerate() {
            index.collect(
                file,
                BlockId(number as u32),
                &block.steps,
                None,
                &mut Vec::new(),
                &mut locales,
            );
        }
        index.entry_sites.sort_by_key(|site| site.line);
        locales.sort_by_key(|(line, _)| *line);
        for locale in file
            .default_lang
            .as_deref()
            .into_iter()
            .chain(locales.into_iter().flat_map(|(_, keys)| keys))
        {
            if locale.is_empty() {
                index.has_unlabeled_text = true;
            } else if !index.languages.iter().any(|known| eq_ci(known, locale)) {
                index.languages.push(locale.into());
            }
        }
        index.conditions.sort_by(|a, b| {
            a.to_ascii_lowercase()
                .cmp(&b.to_ascii_lowercase())
                .then_with(|| a.cmp(b))
        });
        index
    }

    fn collect<'a>(
        &mut self,
        file: &'a Script,
        block: BlockId,
        steps: &[StepId],
        mut previous: Option<i32>,
        path: &mut Vec<i32>,
        locales: &mut Vec<(u32, Vec<&'a str>)>,
    ) {
        // Linked blocks already inherit their own file's declarations. The
        // entry file's language must not label another file's untagged text.
        let original = file[block]
            .languages
            .default_language
            .as_deref()
            .unwrap_or_default();
        let keys = |variants: &'a [(String, String)]| {
            variants
                .iter()
                .map(|(key, _)| {
                    if key.is_empty() {
                        original
                    } else {
                        key.as_str()
                    }
                })
                .collect()
        };
        for &id in steps {
            let step = &file[id];
            let line = step.line_number;
            self.owners.insert(line, block);
            self.lines_by_block
                .entry(block)
                .or_default()
                .insert(line as i32);
            for tag in step.tags.iter().map(|&id| &file[id]) {
                if eq_ci(&tag.name, "track")
                    && let Some(declaration) = track_declaration(tag)
                {
                    self.tracks.entry(line).or_default().push(declaration);
                }
            }
            match &step.kind {
                StepKind::Text { text_variants, .. } => {
                    locales.push((line, keys(text_variants)));
                    previous = Some(line as i32);
                }
                StepKind::Directive { .. } => {
                    self.directive_lines.insert(line);
                }
                StepKind::Flow { .. } => {
                    self.control_stops
                        .entry(line as i32)
                        .or_insert(previous.unwrap_or(line as i32));
                    self.collect_entry(file, block, id, path);
                }
                StepKind::Container {
                    conditions, items, ..
                } => {
                    let limit = step
                        .tags
                        .iter()
                        .map(|&id| &file[id])
                        .find(|tag| eq_ci(&tag.name, "loop"))
                        .and_then(|tag| get_ci(&tag.named_args, "count"))
                        .and_then(TagValue::number)
                        .map(|count| count as i32);
                    if let Some(limit) = limit.filter(|&count| count > 1) {
                        self.loop_limits.insert(line, limit);
                    }
                    self.collect(file, block, conditions, Some(line as i32), path, locales);
                    for &item_id in items {
                        let item = &file[item_id];
                        self.options.insert(item.line_number, item_id);
                        self.lines_by_block
                            .entry(block)
                            .or_default()
                            .insert(item.line_number as i32);
                        locales.push((item.line_number, keys(&item.label_variants)));
                        path.push(item.line_number as i32);
                        if let Some(jump) = item.target_jump {
                            self.collect_entry(file, block, jump, path);
                        }
                        self.collect(
                            file,
                            block,
                            &item.inline_steps,
                            Some(line as i32),
                            path,
                            locales,
                        );
                        path.pop();
                    }
                    previous = Some(line as i32);
                }
                StepKind::Conditional { branches } => {
                    for branch in branches {
                        if let Some(expr) = branch.expression.as_deref()
                            && let Some(name) = extract_condition_name(expr)
                            && !self.conditions.iter().any(|known| eq_ci(known, &name))
                        {
                            self.conditions.push(name);
                        }
                        self.lines_by_block
                            .entry(block)
                            .or_default()
                            .insert(branch.line_number as i32);
                        if !branch.tags.is_empty() {
                            self.conditional_tag_lines.insert(branch.line_number);
                        }
                        self.collect(file, block, &branch.steps, previous, path, locales);
                    }
                }
            }
        }
    }

    fn collect_entry(&mut self, file: &Script, caller: BlockId, flow: StepId, options: &[i32]) {
        if let StepKind::Flow {
            flow_type: FlowType::Jump | FlowType::Call,
            target_label: Some(target),
        } = &file[flow].kind
            && let Some(target) = indexed_target(file, flow, target)
        {
            self.entry_sites.push(EntrySite {
                caller,
                target,
                line: file[flow].line_number,
                options: options.to_vec(),
            });
        }
    }

    fn target_line(&self, file: &Script, line_count: usize, request: &PreviewRequest) -> i32 {
        let mut target = request.target_line;
        if target >= 1
            && target as usize <= line_count
            && !self
                .lines_by_block
                .values()
                .any(|lines| lines.contains(&target))
        {
            let block = request
                .entry_block
                .as_deref()
                .filter(|label| !label.is_empty())
                .map_or(Some(BlockId(0)), |label| file.find_block(label));
            if let Some(lines) = block.and_then(|id| self.lines_by_block.get(&id)) {
                target = lines
                    .range(target..)
                    .next()
                    .or_else(|| lines.last())
                    .copied()
                    .unwrap_or(target);
            }
        }
        self.control_stops.get(&target).copied().unwrap_or(target)
    }

    fn entry_paths(&self, file: &Script, entry: &str) -> Vec<Vec<i32>> {
        let mut paths = Vec::new();
        if let Some(target) = file.find_block(entry) {
            self.paths_to(target, &[], &mut vec![target], &mut paths);
        }
        paths
    }

    fn paths_to(
        &self,
        target: BlockId,
        suffix: &[i32],
        visiting: &mut Vec<BlockId>,
        paths: &mut Vec<Vec<i32>>,
    ) {
        for site in self.entry_sites.iter().filter(|site| site.target == target) {
            if paths.len() == ENTRY_ATTEMPT_LIMIT {
                break;
            }
            if visiting.contains(&site.caller) {
                continue;
            }
            let path: Vec<_> = site.options.iter().chain(suffix).copied().collect();
            if !site.options.is_empty() {
                paths.push(path.clone());
            }
            if paths.len() < ENTRY_ATTEMPT_LIMIT
                && visiting.len() < ENTRY_DEPTH_LIMIT
                && site.caller != BlockId(0)
            {
                visiting.push(site.caller);
                self.paths_to(site.caller, &path, visiting, paths);
                visiting.pop();
            }
        }
    }
}

fn extract_condition_name(expression: &str) -> Option<String> {
    let mut expr = expression.trim();
    while expr.get(..4).is_some_and(|prefix| eq_ci(prefix, "not ")) {
        expr = expr[4..].trim();
    }
    if expr.is_empty() || eq_ci(expr, "true") || eq_ci(expr, "false") || expr == "1" || expr == "0"
    {
        return None;
    }
    Some(expr.to_owned())
}

fn track_declaration(tag: &Tag) -> Option<TrackDeclaration> {
    let Some(TagValue::String(source)) = get_ci(&tag.named_args, "source") else {
        return None;
    };
    let name = match get_ci(&tag.named_args, "name") {
        Some(TagValue::String(name)) => Some(name.clone()),
        _ => None,
    };
    // Core formats normalized track arguments as quoted strings in tag traces.
    let args = tag
        .named_args
        .iter()
        .filter_map(|(key, value)| {
            if let TagValue::String(value) = value {
                Some(format!("{key}=\"{value}\""))
            } else {
                None
            }
        })
        .collect::<Vec<_>>()
        .join(", ");
    Some(TrackDeclaration {
        trace: format!(".{}({args})", tag.name),
        source: source.clone(),
        name,
    })
}

struct ExecutionResult {
    result: PreviewResult,
    entry_found: bool,
    events_before_choice: usize,
}

struct StageEvent {
    event: PreviewStageEvent,
    lane_id: String,
    recording: bool,
    lookahead: bool,
}

struct StageBeat<'a> {
    kind: &'static str,
    line: u32,
    lane_id: &'a str,
    lane_name: Option<&'a str>,
    item_index: Option<i32>,
    after_item: i32,
}

struct Execution<'a> {
    index: &'a ScriptIndex,
    project: &'a ProjectContext,
    request: &'a PreviewRequest,
    target: i32,
    target_block: Option<BlockId>,
    sequencer: &'a mut Sequencer,
    items: Vec<PreviewItem>,
    path: Vec<i32>,
    last_explicit_option: HashMap<u32, u32>,
    decided_presentation: Option<i64>,
    decided_option: Option<ChoiceOption>,
    recording_main: bool,
    track_id: Option<String>,
    created_track_names: HashSet<String>,
    created_tracks: i32,
    retry_main: bool,
    remaining: i32,
    reached: bool,
    current: i32,
    last_text: i32,
    ended: bool,
    limit_hit: bool,
    stopped: bool,
    steps: i32,
    stage: Vec<StageEvent>,
    directive_beats: HashMap<String, (u32, i32)>,
    next_beat: i32,
    events_before_choice: Option<usize>,
    cursor_directive_after_item: Option<i32>,
    stop_directive: Option<(u32, i32)>,
    stop_payload: Option<TextPayload>,
    last_stepped_directive_beat: Option<i32>,
    stage_option_presentation: Option<i64>,
    tail: Option<(TurnResult, usize)>,
    looking_ahead: bool,
    lookahead_done: bool,
    lookahead_steps: i32,
    timing: PresentationController,
    hold_presentation: i64,
    hold_remaining: f64,
}

impl<'a> Execution<'a> {
    fn new(
        sequencer: &'a mut Sequencer,
        index: &'a ScriptIndex,
        project: &'a ProjectContext,
        request: &'a PreviewRequest,
        target: i32,
        path: Vec<i32>,
        direct_entry: bool,
    ) -> Self {
        let mut timing = PresentationController::new(None);
        timing.auto_step_sequencer = false;
        let entry = request
            .entry_block
            .as_deref()
            .filter(|entry| !entry.is_empty());
        let target_block = entry.map_or(Some(BlockId(0)), |entry| {
            sequencer.script().find_block(entry)
        });
        Self {
            index,
            project,
            request,
            target,
            sequencer,
            path,
            timing,
            target_block,
            items: Vec::new(),
            last_explicit_option: HashMap::new(),
            decided_presentation: None,
            decided_option: None,
            recording_main: entry.is_none() || direct_entry,
            track_id: None,
            created_track_names: HashSet::new(),
            created_tracks: 0,
            retry_main: false,
            remaining: request.extra_steps.max(0),
            reached: false,
            current: -1,
            last_text: -1,
            ended: false,
            limit_hit: false,
            stopped: false,
            steps: 0,
            stage: Vec::new(),
            directive_beats: HashMap::new(),
            next_beat: 0,
            events_before_choice: None,
            cursor_directive_after_item: None,
            stop_directive: None,
            stop_payload: None,
            last_stepped_directive_beat: None,
            stage_option_presentation: None,
            tail: None,
            looking_ahead: false,
            lookahead_done: false,
            lookahead_steps: 0,
            hold_presentation: -1,
            hold_remaining: 0.0,
        }
    }

    fn execute(
        mut self,
        start_block: Option<&str>,
        retry_main: bool,
        suppress_lookahead: bool,
    ) -> Result<ExecutionResult, PreviewError> {
        self.retry_main = retry_main;
        // None follows the script. Pinning the entry language here overrides
        // section defaults and can turn a fixed primary into a bilingual line.
        let start = self.sequencer.start(
            start_block,
            self.request.locale.as_deref(),
            self.request.secondary_locale.as_deref(),
        );
        let outcome = self.advance(start).and_then(|()| {
            while !self.stopped {
                self.advance_one()?;
            }
            Ok(())
        });
        if let Err(error) = outcome {
            if error.kind == RuntimeErrorKind::InstructionBudget {
                self.limit_hit |= !self.stopped;
            } else if let Some(handoff) = external_transfer(self.project, &error) {
                if self.recording_main || self.track_id.is_some() {
                    return Err(handoff);
                }
                // This route left the active file before reaching the requested
                // local entry. Try other routes and the direct entry as usual.
            } else if !(retry_main && !self.recording_main && core_exception(&error)) {
                return Err(preview_error(error));
            }
        }
        let entry_found = self.recording_main || self.track_id.is_some();
        let current_index = if self.current >= 0 {
            self.current
        } else {
            self.last_text
        };
        let timing = if !self.ended && !self.limit_hit {
            self.stop_payload
                .as_ref()
                .map(|text| get_timing(self.sequencer.script(), text))
                .transpose()?
        } else {
            None
        };
        let locale = self.sequencer.requested_language().map(str::to_owned);
        let secondary_locale = self.sequencer.secondary_language().map(str::to_owned);

        let pending = matches!(
            self.items.last(),
            Some(PreviewItem::Choice { pending: true, .. })
        );
        if entry_found
            && !suppress_lookahead
            && !self.ended
            && !self.limit_hit
            && self.steps < STEP_LIMIT
            && !pending
        {
            self.looking_ahead = true;
            self.lookahead_steps = self.steps;
            if let Some((turn, start)) = self.tail.take() {
                self.deliver_lookahead(&turn, start);
            }
            while !self.lookahead_done && self.lookahead_steps < STEP_LIMIT {
                if let Err(error) = self.advance_one() {
                    if !core_exception(&error) {
                        return Err(preview_error(error));
                    }
                    break;
                }
            }
        }
        let events_before_choice = self.events_before_choice.unwrap_or(self.stage.len());
        let events = std::mem::take(&mut self.stage)
            .into_iter()
            .map(|event| self.finalize_event(event, current_index))
            .collect();
        Ok(ExecutionResult {
            entry_found,
            events_before_choice,
            result: PreviewResult {
                id: self.request.id,
                ok: true,
                items: self.items,
                current_index,
                stop_line: self.stop_directive.map(|(line, _)| line),
                timing,
                ended: self.ended,
                step_limit_hit: self.limit_hit,
                languages: self.index.languages.clone(),
                has_unlabeled_text: self.index.has_unlabeled_text,
                conditions: self.index.conditions.clone(),
                locale,
                secondary_locale,
                error: None,
                stage: Some(PreviewStage { events }),
            },
        })
    }

    fn advance_one(&mut self) -> Result<(), RuntimeError> {
        let turn = match self.sequencer.status() {
            ExecutionStatus::Completed => {
                if self.looking_ahead {
                    self.lookahead_done = true;
                } else {
                    self.ended = true;
                    self.stopped = true;
                }
                return Ok(());
            }
            ExecutionStatus::SuspendedAtBeat => {
                let token = self.sequencer.current_presentation_token();
                if self.hold_presentation != token.presentation_id {
                    self.hold_presentation = token.presentation_id;
                    self.timing
                        .setup_for_current_beat(self.sequencer)
                        .map_err(|error| error.error)?;
                    self.hold_remaining = self.timing.hold_duration();
                }
                let until_gate = self.time_until_gate();
                if self.hold_remaining > 0.0 || until_gate == 0.0 {
                    let delta = if self.hold_remaining.is_nan() || self.hold_remaining < until_gate
                    {
                        self.hold_remaining
                    } else {
                        until_gate
                    };
                    self.hold_remaining = max(0.0, self.hold_remaining - delta);
                    self.advance_clocks(delta)
                } else {
                    self.sequencer.step_with_token(&token)
                }
            }
            ExecutionStatus::AwaitingChoice => {
                let choice = self
                    .sequencer
                    .current_choice()
                    .expect("awaiting a choice")
                    .clone();
                let selected = if self.looking_ahead {
                    self.decided_option
                        .clone()
                        .filter(|_| self.decided_presentation == Some(choice.presentation_id))
                } else {
                    self.decide_choice(&choice).cloned()
                };
                let Some(selected) = selected else {
                    if self.looking_ahead {
                        self.lookahead_done = true;
                    } else {
                        self.stopped = true;
                    }
                    return Ok(());
                };
                if !self.looking_ahead {
                    self.collect_option(&choice, &selected, None);
                }
                self.sequencer.submit_choice_with_token(
                    &selected.id,
                    &self.sequencer.current_presentation_token(),
                )
            }
            ExecutionStatus::WaitingForClock | ExecutionStatus::WaitingForTrack => {
                let gate = self.time_until_gate();
                self.advance_clocks(if gate == f64::INFINITY { 0.0 } else { gate })
            }
            ExecutionStatus::Ready => self.sequencer.step(None),
            status => {
                return Err(RuntimeError {
                    kind: RuntimeErrorKind::Argument,
                    message: format!("Unexpected execution status: {status:?}."),
                    line: None,
                    column: None,
                    argument: None,
                    code: DiagnosticCode::RuntimeError,
                    params: Box::default(),
                });
            }
        };
        self.advance(turn)
    }

    fn time_until_gate(&self) -> f64 {
        self.sequencer
            .get_pending_clock_gates()
            .into_iter()
            .map(|gate| max(0.0, gate.position - gate.clock_position.unwrap_or(0.0)))
            .fold(f64::INFINITY, |nearest, gate| {
                if gate.is_nan() || gate < nearest {
                    gate
                } else {
                    nearest
                }
            })
    }

    fn advance_clocks(&mut self, delta: f64) -> OperationResult {
        let mut sources: Vec<(String, Option<f64>)> = Vec::new();
        for clock in self.sequencer.get_clocks() {
            if let Some(name) = clock.source_name {
                let sample = Some(clock.position.unwrap_or(0.0) + delta);
                if let Some((_, previous)) = sources.iter_mut().find(|(source, _)| *source == name)
                {
                    *previous = sample;
                } else {
                    sources.push((name, sample));
                }
            }
        }
        let session = self.sequencer.current_session_id().to_owned();
        self.sequencer
            .update_clocks(delta, Some(&sources), &session)
    }

    fn advance(&mut self, result: OperationResult) -> Result<(), RuntimeError> {
        let before = if self.looking_ahead {
            self.lookahead_steps
        } else {
            self.steps
        };
        match result {
            Ok(turn) => self.deliver(turn),
            Err(error) => {
                self.deliver(error.turn);
                return Err(error.error);
            }
        }
        // Clock-only operations and other non-yielding advances also spend a step.
        if self.looking_ahead {
            if self.lookahead_steps == before {
                self.lookahead_steps += 1;
            }
        } else if !self.stopped && self.steps == before {
            self.count_step();
        }
        Ok(())
    }

    fn deliver(&mut self, turn: TurnResult) {
        if self.looking_ahead {
            self.deliver_lookahead(&turn, 0);
            return;
        }
        let in_entry = self.is_entry(self.sequencer.current_block_label());
        for (index, &delivery) in turn.deliveries.iter().enumerate() {
            if self.stopped {
                self.tail = Some((turn, index));
                break;
            }
            self.collect_directive(&turn, delivery);
            match delivery.kind {
                TurnDeliveryKind::Diagnostic => self.on_trace(&turn.diagnostics[delivery.index]),
                TurnDeliveryKind::Output => {
                    let output = &turn.outputs[delivery.index];
                    let before = self.items.len() as i32;
                    self.on_output(output, in_entry);
                    self.collect_presentation(output, before);
                }
                _ => {}
            }
        }
    }

    fn deliver_lookahead(&mut self, turn: &TurnResult, start: usize) {
        for &delivery in &turn.deliveries[start..] {
            if self.lookahead_done || self.lookahead_steps >= STEP_LIMIT {
                break;
            }
            if delivery.kind == TurnDeliveryKind::Output {
                let output = &turn.outputs[delivery.index];
                if self.ends_recording(output)
                    || (output.kind == StoryOutputKind::Content
                        && (output
                            .payload
                            .as_ref()
                            .is_some_and(|text| text.step_type == StepType::Text)
                            || output.choice.is_some()))
                {
                    self.lookahead_done = true;
                    break;
                }
                if output.kind == StoryOutputKind::Content {
                    self.lookahead_steps += 1;
                }
            }
            self.collect_directive(turn, delivery);
        }
    }

    fn on_trace(&mut self, trace: &ExecutionTrace) {
        if self.recording_main
            || self.retry_main
            || self.track_id.is_some()
            || trace.lane_id != "root"
            || trace.kind != TraceKind::Tag
        {
            return;
        }
        let Some(declaration) = self
            .index
            .tracks
            .get(&trace.line_number)
            .and_then(|entries| {
                entries
                    .iter()
                    .rev()
                    .find(|entry| entry.trace == trace.message)
            })
        else {
            return;
        };
        if declaration
            .name
            .as_ref()
            .is_some_and(|name| !self.created_track_names.insert(name.clone()))
        {
            return;
        }
        self.created_tracks += 1;
        if self.is_entry(&declaration.source) {
            self.track_id = Some(format!("track-{}", self.created_tracks));
        }
    }

    fn is_entry(&self, label: &str) -> bool {
        self.request
            .entry_block
            .as_deref()
            .is_some_and(|entry| eq_ci(entry, label))
    }

    fn target_owns(&self, line: u32) -> bool {
        self.index
            .owners
            .get(&line)
            .is_some_and(|owner| Some(*owner) == self.target_block)
    }

    fn ends_recording(&self, output: &StoryOutput) -> bool {
        output.kind == StoryOutputKind::SessionEnded
            || (output.kind == StoryOutputKind::TrackEnded
                && self.track_id.as_deref() == Some(&output.track_id))
    }

    fn on_output(&mut self, output: &StoryOutput, in_entry: bool) {
        if self.ends_recording(output) {
            self.ended = true;
            self.stopped = true;
            return;
        }
        if output.kind != StoryOutputKind::Content {
            return;
        }
        let text = output.payload.as_ref();
        let choice = output.choice.as_ref();
        if output.is_main && self.track_id.is_none() && !self.recording_main {
            self.recording_main = match text.map(|text| text.step_type) {
                Some(StepType::Text) => in_entry,
                Some(StepType::Directive) => self.target_owns(text.unwrap().line_number),
                _ => choice.is_some() && in_entry,
            };
        }
        let recording = if output.is_main {
            self.recording_main
        } else {
            self.track_id.as_deref() == Some(&output.track_id)
        };
        if recording {
            if let Some(text) = text.filter(|text| text.step_type == StepType::Text) {
                self.record_line(text);
            } else if let Some(text) = text.filter(|text| {
                text.step_type == StepType::Directive
                    && (self.reached || text.line_number as i32 == self.target)
            }) {
                self.record_directive(text.line_number, &output.track_id);
            } else if let Some(choice) = choice {
                self.record_choice(choice);
            }
            if self.reached && self.remaining == 0 {
                self.stopped = true;
                self.stop_payload = text.cloned();
            }
        }
        self.count_step();
    }

    fn record_line(&mut self, text: &TextPayload) {
        self.items.push(PreviewItem::Line {
            line_number: text.line_number,
            speaker_id: text.speaker_id.clone(),
            speaker_name: text
                .speaker_name
                .as_ref()
                .map(|name| name.primary.content.clone()),
            speaker_locale: text
                .speaker_name
                .as_ref()
                .and_then(|name| name.primary.actual_language.clone()),
            text: preview_text(&text.text),
        });
        self.last_text = self.items.len() as i32 - 1;
        let line = text.line_number as i32;
        let transferred = text.file_path.as_deref().is_some_and(|path| {
            self.request
                .entry_path
                .as_deref()
                .is_some_and(|entry| entry != path)
        });
        if !self.reached
            && (transferred
                || line == self.target
                || (line > self.target && self.target_owns(text.line_number)))
        {
            self.reached = true;
            self.current = self.last_text;
        } else {
            self.count_extra();
        }
    }

    fn record_directive(&mut self, line: u32, track: &str) {
        if self.reached {
            self.remaining -= 1;
        } else {
            self.reached = true;
            self.cursor_directive_after_item = Some(self.last_text);
        }
        self.current = self.last_text;
        let (_, beat) = self.directive_beats[track];
        self.last_stepped_directive_beat = Some(beat);
        if self.remaining == 0 {
            self.stop_directive = Some((line, beat));
        }
    }

    fn count_extra(&mut self) {
        if self.reached {
            self.remaining -= 1;
            self.current = self.items.len() as i32 - 1;
        }
    }

    fn count_step(&mut self) {
        self.steps += 1;
        if self.steps >= STEP_LIMIT && !self.stopped {
            self.limit_hit = true;
            self.stopped = true;
        }
    }

    fn decide_choice(&mut self, choice: &ChoicePayload) -> Option<&ChoiceOption> {
        // The delivered snapshot and the subsequent input refer to the same decision.
        if self.decided_presentation != Some(choice.presentation_id) {
            self.decided_presentation = Some(choice.presentation_id);
            self.decided_option = self.select_choice(choice).cloned();
        }
        self.decided_option.as_ref()
    }

    fn select_choice<'b>(&mut self, choice: &'b ChoicePayload) -> Option<&'b ChoiceOption> {
        let selectable = || choice.options.iter().filter(|option| option.can_select);
        if let Some((index, option)) = self.path.iter().enumerate().find_map(|(index, &line)| {
            selectable()
                .find(|option| option.line_number as i32 == line)
                .map(|option| (index, option))
        }) {
            self.path.remove(index);
            if !choice.is_loop {
                self.last_explicit_option
                    .insert(choice.line_number, option.line_number);
            }
            return Some(option);
        }
        if self.reached || choice.line_number as i32 == self.target {
            return None;
        }
        if choice.is_loop {
            return selectable()
                .find(|option| {
                    self.option_flows(option)
                        .any(|(flow, _)| flow == FlowType::Break)
                })
                .or_else(|| {
                    selectable().find(|option| {
                        self.option_flows(option).any(|(flow, target)| {
                            flow == FlowType::Jump
                                && target.is_some_and(|target| self.is_entry(target))
                        })
                    })
                })
                .or_else(|| selectable().find(|option| option.marker == '*'))
                .or_else(|| {
                    if self.index.loop_limits.contains_key(&choice.line_number) {
                        selectable().next()
                    } else {
                        None
                    }
                });
        }
        self.last_explicit_option
            .get(&choice.line_number)
            .and_then(|&line| selectable().find(|option| option.line_number == line))
            .or_else(|| selectable().next())
    }

    fn option_flows(
        &self,
        option: &ChoiceOption,
    ) -> impl Iterator<Item = (FlowType, Option<&str>)> {
        self.index
            .options
            .get(&option.line_number)
            .into_iter()
            .flat_map(|&id| {
                let item = &self.sequencer.script()[id];
                item.target_jump.iter().chain(&item.inline_steps)
            })
            .filter_map(|&id| match &self.sequencer.script()[id].kind {
                StepKind::Flow {
                    flow_type,
                    target_label,
                } => Some((*flow_type, target_label.as_deref())),
                _ => None,
            })
    }

    fn record_choice(&mut self, choice: &ChoicePayload) {
        let selected = self.decide_choice(choice);
        let pending = selected.is_none();
        let options = choice
            .options
            .iter()
            .map(|option| PreviewOption {
                line_number: option.line_number,
                text: preview_text(&option.text),
                chosen: selected.is_some_and(|selected| selected.id == option.id),
                can_select: option.can_select,
            })
            .collect();
        self.items.push(PreviewItem::Choice {
            line_number: choice.line_number,
            pending,
            is_loop: choice.is_loop,
            loop_limit: self.index.loop_limits.get(&choice.line_number).copied(),
            options,
        });
        self.count_extra();
        if !self.reached && choice.line_number as i32 == self.target {
            self.reached = true;
            self.current = self.items.len() as i32 - 1;
        } else if !self.reached && pending && choice.is_loop {
            self.current = self.items.len() as i32 - 1;
        }
        self.stopped = pending;
    }

    fn next_beat(&mut self) -> i32 {
        let beat = self.next_beat;
        self.next_beat += 1;
        beat
    }

    fn collect_directive(&mut self, turn: &TurnResult, delivery: TurnDelivery) {
        match delivery.kind {
            TurnDeliveryKind::Diagnostic => {
                let trace = &turn.diagnostics[delivery.index];
                if trace.kind == TraceKind::Node
                    && self.index.directive_lines.contains(&trace.line_number)
                {
                    let beat = self.next_beat();
                    self.directive_beats
                        .insert(trace.lane_id.clone(), (trace.line_number, beat));
                }
            }
            TurnDeliveryKind::LaneTags => {
                let dispatch = &turn.lane_tag_dispatches[delivery.index];
                let line = dispatch.line_number;
                let beat = if self.index.conditional_tag_lines.contains(&line) {
                    self.next_beat()
                } else if self.index.directive_lines.contains(&line) {
                    // Await tags can interrupt a directive's dispatch. Keep its beat number.
                    match self.directive_beats.get(&dispatch.lane_id) {
                        Some(&(previous, beat)) if previous == line => beat,
                        _ => {
                            let beat = self.next_beat();
                            self.directive_beats
                                .insert(dispatch.lane_id.clone(), (line, beat));
                            beat
                        }
                    }
                } else {
                    return;
                };
                self.add_tags(
                    &dispatch.tags,
                    beat,
                    StageBeat {
                        kind: "directive",
                        line,
                        lane_id: &dispatch.lane_id,
                        lane_name: Some(&dispatch.lane_name),
                        item_index: None,
                        after_item: self.items.len() as i32 - 1,
                    },
                );
            }
            _ => {}
        }
    }

    fn collect_presentation(&mut self, output: &StoryOutput, before: i32) {
        if output.kind != StoryOutputKind::Content {
            return;
        }
        let item_index = (self.items.len() as i32 > before).then_some(before);
        if let Some(text) = output
            .payload
            .as_ref()
            .filter(|text| text.step_type == StepType::Text)
        {
            let beat = self.next_beat();
            self.add_tags(
                &text.tags,
                beat,
                StageBeat {
                    kind: "line",
                    line: text.line_number,
                    lane_id: &output.track_id,
                    lane_name: output.track_name.as_deref(),
                    item_index,
                    after_item: before - 1,
                },
            );
        } else if let Some(choice) = &output.choice {
            self.events_before_choice.get_or_insert(self.stage.len());
            let beat = self.next_beat();
            self.add_tags(
                &choice.tags,
                beat,
                StageBeat {
                    kind: "choice",
                    line: choice.line_number,
                    lane_id: &output.track_id,
                    lane_name: output.track_name.as_deref(),
                    item_index,
                    after_item: before - 1,
                },
            );
            if item_index.is_some()
                && let Some(selected) = self.decided_option.clone()
            {
                self.collect_option(choice, &selected, item_index);
            }
        }
    }

    fn collect_option(
        &mut self,
        choice: &ChoicePayload,
        selected: &ChoiceOption,
        item_index: Option<i32>,
    ) {
        if self.stage_option_presentation == Some(choice.presentation_id) {
            return;
        }
        self.stage_option_presentation = Some(choice.presentation_id);
        let beat = self.next_beat();
        self.add_tags(
            &selected.tags,
            beat,
            StageBeat {
                kind: "option",
                line: selected.line_number,
                lane_id: "root",
                lane_name: None,
                item_index,
                after_item: self.items.len() as i32 - 1,
            },
        );
    }

    fn add_tags(&mut self, tags: &[TagId], beat: i32, at: StageBeat<'_>) {
        for tag in tags
            .iter()
            .map(|&id| &self.sequencer.script()[id])
            .filter(|tag| !builtin_tag(&tag.name))
        {
            self.stage.push(StageEvent {
                lane_id: at.lane_id.to_owned(),
                recording: self.recording_main || self.track_id.is_some(),
                lookahead: self.looking_ahead,
                event: PreviewStageEvent {
                    beat,
                    kind: at.kind,
                    line_number: at.line,
                    lane: (at.lane_id != "root").then(|| {
                        at.lane_name
                            .filter(|name| !name.is_empty())
                            .unwrap_or(at.lane_id)
                            .to_owned()
                    }),
                    name: tag.name.clone(),
                    positional_args: tag.positional_args.iter().map(json_scalar).collect(),
                    named_args: tag
                        .named_args
                        .iter()
                        .map(|(name, value)| (name.clone(), json_scalar(value)))
                        .collect(),
                    item_index: at.item_index,
                    after_item: at.after_item,
                    reached: false,
                    at_current: false,
                },
            });
        }
    }

    fn finalize_event(&self, entry: StageEvent, index: i32) -> PreviewStageEvent {
        let mut event = entry.event;
        if let Some((_, beat)) = self.stop_directive {
            event.reached = !entry.lookahead;
            event.at_current = !entry.lookahead && event.beat == beat;
            return event;
        }
        let in_target_lane = if let Some(track) = &self.track_id {
            &entry.lane_id == track
        } else {
            entry.lane_id == "root" && self.target_owns(event.line_number)
        };
        let target_directive = in_target_lane && event.line_number as i32 <= self.target;
        let at_target = self.request.extra_steps <= 0 && target_directive;
        if entry.lookahead {
            event.reached = at_target;
            event.at_current = at_target;
            return event;
        }
        let directive = event.kind == "directive";
        event.reached = true;
        event.at_current = if index == -1 {
            entry.recording
        } else {
            event.item_index == Some(index)
                || (directive
                    && (entry.recording || target_directive)
                    && (event.after_item == index - 1
                        || (event.after_item == index
                            && self.cursor_directive_after_item == Some(index)
                            && at_target)))
        };
        if directive
            && ((self.request.extra_steps > 0
                && Some(event.after_item) == self.cursor_directive_after_item
                && target_directive)
                || self
                    .last_stepped_directive_beat
                    .is_some_and(|beat| event.beat <= beat))
        {
            event.at_current = false;
        }
        event
    }
}

fn preview_text(text: &LocalizedTextOutput) -> PreviewText {
    PreviewText {
        text: text.primary.content.clone(),
        actual_locale: text.primary.actual_language.clone(),
        requested_locale: text.primary.requested_language.clone(),
        secondary_text: text.secondary.as_ref().map(|value| value.content.clone()),
        secondary_text_locale: text
            .secondary
            .as_ref()
            .and_then(|value| value.actual_language.clone()),
    }
}

fn json_scalar(value: &TagValue) -> Json {
    match value {
        TagValue::String(text) => text.as_str().into(),
        TagValue::Bool(flag) => (*flag).into(),
        TagValue::Integer(integer) => (*integer).into(),
        TagValue::Number(number) if number.is_finite() => float(*number),
        TagValue::Number(number) => format_f64(*number).into(),
    }
}

fn core_exception(error: &RuntimeError) -> bool {
    error.kind != RuntimeErrorKind::Argument
}

fn external_transfer(project: &ProjectContext, error: &RuntimeError) -> Option<PreviewError> {
    if error.code != DiagnosticCode::MissingSection {
        return None;
    }
    let action @ (DiagnosticAction::Jump | DiagnosticAction::Call) = error.params.action? else {
        return None;
    };
    project
        .reference_diagnostic(
            error.params.target.as_deref()?,
            action,
            error.line.unwrap_or(0),
        )
        .filter(|diagnostic| diagnostic.code == DiagnosticCode::ExternalSection)
        .map(PreviewError::from)
}

fn preview_error(error: RuntimeError) -> PreviewError {
    PreviewError {
        line: error.line.unwrap_or(0),
        column: error.column.unwrap_or(0),
        message: error.message,
        code: error.code,
        params: *error.params,
    }
}

fn max(a: f64, b: f64) -> f64 {
    if a.is_nan() || b.is_nan() {
        f64::NAN
    } else {
        a.max(b)
    }
}

// A delivered auxiliary payload may no longer be live. Build an isolated beat
// with just its text and timing tags, so the Core controller evaluates that beat.
fn timing_probe(
    file: &Script,
    text: &TextPayload,
    reading: bool,
) -> Result<PresentationController, PreviewError> {
    let mut probe = if text.step_type == StepType::Directive {
        parse("#")
    } else {
        parse(": timing")
    }
    .expect("valid timing probe");
    let id = probe.blocks[0].steps[0];
    let locale = text.text.primary.actual_language.as_deref();
    if let StepKind::Text {
        text_variants,
        text_variant_segments,
        ..
    } = &mut probe[id].kind
    {
        *text_variants = vec![(locale.unwrap_or_default().into(), text.content().into())];
        text_variant_segments.clear();
    }
    if reading {
        probe.tags.push(Tag {
            name: "wait".into(),
            ..Tag::default()
        });
    } else {
        probe.tags = text
            .tags
            .iter()
            .map(|&id| &file[id])
            .filter(|tag| eq_ci(&tag.name, "wait") || eq_ci(&tag.name, "next"))
            .cloned()
            .collect();
    }
    probe[id].tags = (0..probe.tags.len() as u32).map(TagId).collect();
    let mut session = Sequencer::new(probe);
    session
        .start(None, locale, None)
        .map_err(|error| preview_error(error.error))?;
    let mut controller = PresentationController::new(None);
    controller.auto_step_sequencer = false;
    controller
        .setup_for_current_beat(&mut session)
        .map_err(|error| preview_error(error.error))?;
    Ok(controller)
}

fn get_timing(file: &Script, text: &TextPayload) -> Result<PreviewTiming, PreviewError> {
    let controller = timing_probe(file, text, false)?;
    let minimum_hold = controller.minimum_hold_duration();
    let auto_advance = controller
        .auto_advance_on_hold_end()
        .then(|| max(minimum_hold, controller.auto_advance_duration()));
    let directive = text.step_type == StepType::Directive;
    let reading = if directive {
        None
    } else {
        Some(timing_probe(file, text, true)?.minimum_hold_duration())
    };
    Ok(PreviewTiming {
        kind: if directive { "directive" } else { "line" },
        minimum_hold,
        auto_advance,
        reading,
    })
}
