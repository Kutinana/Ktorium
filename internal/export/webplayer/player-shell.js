import {stageDeliveries} from './stage-deliveries.js';
import {mountStage} from './stage-view.js';
import {createKtoryWasm} from './ktory-wasm.js';
import {assetResolver, initialStage, reduceStage, stageTags} from './stage-reducer.js';
import {stageRenderer} from './stage-renderer.js';
import {stageAudio} from './stage-audio.js';

const $ = id => document.getElementById(id);
const labels = {
  en: {start: 'Start reading', continue: 'Continue', load: 'Load', save: 'Save', saves: 'Saves', history: 'History',
    settings: 'Settings', auto: 'Auto', skip: 'Skip', close: 'Close', fullscreen: 'Fullscreen', diagnostics: 'Diagnostics',
    advance: 'Next', shortcuts: 'Single-key shortcuts',
    primary: 'Language', automatic: 'Automatic', secondary: 'Second language', off: 'Off', master: 'Master', bgm: 'Music', ambience: 'Ambience',
    voice: 'Voice', se: 'Effects', muted: 'Mute', empty: 'Empty', end: 'End', line: 'Line', noHistory: 'No history yet',
    updated: 'The story changed. Check the restored position.', retry: 'Start again?', chapter: 'Start this section again?', unavailable: 'Save unavailable'},
  zh: {start: '开始阅读', continue: '继续阅读', load: '读取', save: '保存', saves: '存档', history: '历史',
    settings: '设置', auto: '自动', skip: '快进', close: '关闭', fullscreen: '全屏', diagnostics: '诊断',
    advance: '继续', shortcuts: '单键快捷键',
    primary: '主语言', automatic: '自动', secondary: '副语言', off: '关闭', master: '主音量', bgm: '配乐', ambience: '环境音',
    voice: '语音', se: '音效', muted: '静音', empty: '空存档', end: '结束', line: '行', noHistory: '还没有阅读记录',
    updated: '作品已更新，请检查恢复位置。', retry: '从头开始？', chapter: '从这一节开头继续？', unavailable: '无法存读档'},
  ja: {start: '読み始める', continue: '続きから', load: 'ロード', save: 'セーブ', saves: 'セーブ', history: '履歴',
    settings: '設定', auto: 'オート', skip: 'スキップ', close: '閉じる', fullscreen: '全画面', diagnostics: '診断',
    advance: '次へ', shortcuts: '単一キーショートカット',
    primary: '主言語', automatic: '自動', secondary: '副言語', off: 'なし', master: '全体', bgm: '音楽', ambience: '環境音',
    voice: 'ボイス', se: '効果音', muted: '消音', empty: '空きスロット', end: '終了', line: '行', noHistory: '履歴はまだありません',
    updated: '作品が更新されました。再開位置をご確認ください。', retry: '最初から読み直しますか？',
    chapter: 'この節の最初から再開しますか？', unavailable: 'セーブを利用できません'},
};
const uiLanguage = navigator.language.split('-')[0];
const text = labels[uiLanguage] ?? labels.en;
const notices = new Set();

function report(severity, code, message, line) {
  const detail = `[${code}]${line ? ' ' + text.line + ' ' + line + ':' : ''} ${message}`;
  if (notices.has(detail)) return;
  notices.add(detail);
  console[severity === 'error' ? 'error' : 'warn'](detail);
  const item = document.createElement('li');
  item.textContent = detail;
  $('diagnostic-list').append(item);
  if ($('diagnostic-list').children.length > 200) {
    $('diagnostic-list').firstElementChild.remove();
    notices.delete(notices.values().next().value);
  }
  $('diagnostic-count').textContent = notices.size;
  $('diagnostics').hidden = false;
  if (severity === 'error') $('diagnostics').open = true;
}

async function fetchFile(relative, convert) {
  const response = await fetch(new URL(relative, document.baseURI));
  if (!response.ok) throw new Error(`${relative} (HTTP ${response.status})`);
  return convert(response);
}
function projectFileUrl(path) {
  if (typeof path !== 'string' || !/\.ktr$/i.test(path) || /[\\:#]/.test(path) ||
      path.split('/').some(part => !part || part === '.' || part === '..')) {
    throw new Error('Invalid export project path: ' + path);
  }
  return './story/' + path.split('/').map(encodeURIComponent).join('/');
}
async function loadStageFont(player, role, font) {
  if (!font) return;
  try {
    const directory = new URL('./assets/fonts/', document.baseURI);
    const url = new URL(font.path, document.baseURI);
    if (url.origin !== directory.origin || !url.pathname.startsWith(directory.pathname)) {
      throw new Error('Expected a bundled font in assets/fonts/.');
    }
    const family = role === 'speaker' ? 'KtoryExportSpeaker' : 'KtoryExportContent';
    const weight = String(font.weight);
    const style = font.italic ? 'italic' : 'normal';
    const face = await new FontFace(family, 'url(' + JSON.stringify(url.href) + ')', {weight, style}).load();
    document.fonts.add(face);
    player.style.setProperty('--project-' + role + '-weight', weight);
    player.style.setProperty('--project-' + role + '-style', style);
    player.setAttribute('data-project-' + role + '-font', '');
  } catch (error) {
    report('warning', 'font.unavailable', role + ': ' + font.path + ' (' + error.message + ')');
  }
}
function button(label, click) {
  const item = document.createElement('button');
  item.type = 'button';
  item.textContent = label;
  item.addEventListener('click', click);
  return item;
}

async function boot() {
  const [manifest, definitions, runtime] = await Promise.all([
    fetchFile('./manifest.json', response => response.json()),
    fetchFile('./runtime/standard_tags.json', response => response.json()),
    createKtoryWasm(undefined, 0),
  ]);
  if (manifest.schemaVersion !== 1) throw new Error('Unsupported export manifest.');
  const files = manifest.files && Object.fromEntries(await Promise.all(manifest.files.map(async path =>
    [path, await fetchFile(projectFileUrl(path), response => response.text())])));
  const source = files ? null : await fetchFile(manifest.entry, response => response.text());
  const entryPath = manifest.entryPath ?? manifest.entry.replace(/^(?:\.\/)?story\//, '');
  const defaultEntry = {file: files ? entryPath : undefined, block: files ? manifest.entryBlock ?? null : null};
  const player = $('player');
  mountStage(player, $('dialogue'));
  for (const role of ['speaker', 'content']) void loadStageFont(player, role, manifest.fonts?.[role]);
  const session = runtime.createSession();
  function startStory(target, {file, block}) {
    if (!files) return target.start(source, primary, block, secondary, 0);
    if (!target.startProject) throw new Error('This runtime does not support project exports.');
    return target.startProject(files, file, primary, block, secondary, 0);
  }
  const assets = assetResolver(manifest, report);
  const normalize = stageTags(definitions, report);
  const audio = stageAudio(assets, report);
  const renderer = stageRenderer(player, assets, report);
  const saveKey = 'ktorium:h5:' + (manifest.preview ? 'preview:' : '') + manifest.projectId + ':';
  const ratios = {'16:9': 16 / 9, '16:10': 16 / 10, '4:3': 4 / 3};
  let stage = initialStage();
  let state;
  // null lets each section use its own baseline, even when the file has one.
  let primary = null;
  let secondary = null;
  let busy = false;
  let broken = false;
  let auto = false;
  let skip = false;
  let panel = '';
  let panelOpenedAt = 0;
  let history = [];
  let activeText;
  let printTime = 0;
  let holdUntil = 0;
  let deferredTick = 0;
  let autoAt = 0;
  let visibleVoice;
  let presented = -1;
  let lastTime;
  let pendingAutoSave = false;
  let selectedEntry = defaultEntry;
  let storageAvailable = true;
  let clockWait;

  function updateTitle() {
    const language = (primary ?? manifest.defaultLocale)?.toLowerCase();
    const titles = Object.entries(manifest.titles ?? {});
    const title = titles.find(([locale]) => locale.toLowerCase() === language)?.[1] ??
      titles.find(([locale]) => locale.toLowerCase().split('-')[0] === language?.split('-')[0])?.[1] ??
      manifest.title;
    document.title = title;
    $('title').textContent = title;
  }
  document.documentElement.lang = uiLanguage in labels ? uiLanguage : 'en';
  document.body.dataset.theme = manifest.theme;
  document.querySelectorAll('[data-label]').forEach(element => { element.textContent = text[element.dataset.label]; });
  player.style.setProperty('--ratio', ratios[manifest.aspectRatio] ?? ratios['16:9']);
  if (manifest.coverImage) {
    const coverImage = new URL(manifest.coverImage, document.baseURI);
    $('cover').classList.add('has-image');
    $('cover').style.backgroundImage = 'linear-gradient(#100d0b55,#100d0bdf), url(' + JSON.stringify(coverImage.href) + ')';
  }
  if (manifest.customCss) {
    const stylesheet = document.createElement('link');
    stylesheet.rel = 'stylesheet';
    stylesheet.href = './custom.css';
    stylesheet.onerror = () => report('warning', 'asset.custom-css', stylesheet.href);
    document.head.append(stylesheet);
  }

  function storage(action, fallback) {
    if (!storageAvailable) return fallback;
    try {
      return action(window.localStorage);
    } catch (error) {
      report('warning', 'save.storage', String(error));
      if (error.name === 'SecurityError') storageAvailable = false;
      return fallback;
    }
  }
  function loadSlot(slot) {
    return storage(store => JSON.parse(store.getItem(saveKey + slot)), null);
  }
  const pref = storage(store => JSON.parse(store.getItem(saveKey + 'preferences')), null) ?? {};
  if (manifest.locales.includes(pref.primary)) primary = pref.primary;
  updateTitle();
  if (manifest.locales.includes(pref.secondary)) secondary = pref.secondary;
  let shortcuts = pref.shortcuts !== false;
  const levels = {master: 1, bgm: 1, ambience: 1, voice: 1, se: 1, muted: false, ...pref.levels};
  audio.volume(levels);
  const persist = () => storage(store => store.setItem(saveKey + 'preferences', JSON.stringify({primary, secondary, levels, shortcuts})));

  async function save(slot) {
    if (!state?.sessionId || !['SuspendedAtBeat', 'AwaitingChoice', 'WaitingForClock', 'WaitingForTrack'].includes(state.status)) return;
    if (slot === 0 && !state.payload && !state.choice && state.activePresentations.length === 0) return;
    const line = state.payload?.lineNumber ?? state.choice?.lineNumber ?? activeText?.lineNumber ?? 0;
    const file = state.payload?.filePath ?? state.choice?.filePath ?? activeText?.filePath ?? selectedEntry.file;
    const blocks = manifest.sections ?? [];
    const section = blocks.find(block => block.filePath === file && block.name !== 'root' &&
      block.startLine <= line && line <= block.endLine)?.name ??
      (files && blocks.some(block => block.filePath === file && block.name === 'root') ? 'root' :
        file === selectedEntry.file ? selectedEntry.block : null);
    try {
      const current = await session.exportSnapshot();
      const entry = {
        savedAt: new Date().toISOString(), coreRevision: manifest.coreRevision, line, section, file, entry: selectedEntry,
        snippet: state.payload?.text?.primary?.content?.slice(0, 100) ?? '',
        snapshot: current.snapshot, stage, primary, secondary, history: history.slice(-200),
        audio: {bgm: audio.time('bgm'), ambience: audio.time('ambience')},
      };
      storage(store => store.setItem(saveKey + slot, JSON.stringify(entry)));
      $('continue').hidden = !loadSlot(0);
    } catch (error) {
      if (slot !== 0) report('warning', 'save.snapshot', error.message, line);
    }
  }

  function localized(element, value, limit, role = 'content') {
    if (element.dataset.storyFont !== role) element.dataset.storyFont = role;
    const chars = Array.from(value?.content ?? '');
    element.textContent = limit === undefined ? chars.join('') : chars.slice(0, limit).join('');
    element.lang = value?.actualLanguage ?? '';
  }
  function renderText(rebuildChoices) {
    const payload = activeText;
    localized($('speaker'), payload?.speakerName?.primary, undefined, 'speaker');
    localized($('body'), payload?.text?.primary, printTime);
    localized($('secondary'), payload?.text?.secondary);
    if (state.status === 'Completed' && !payload) {
      delete $('body').dataset.storyFont;
      $('body').textContent = text.end;
    }
    if (!rebuildChoices) return;
    $('choices').replaceChildren();
    for (const option of state.choice?.options ?? []) {
      const item = button('', () => choose(option));
      localized(item, option.text.primary);
      item.disabled = !option.canSelect;
      if (option.text.secondary) {
        const second = document.createElement('div');
        second.className = 'secondary';
        localized(second, option.text.secondary);
        item.append(second);
      }
      $('choices').append(item);
    }
    const auxiliaries = new Map();
    for (const current of [...state.retainedPresentations, ...state.activePresentations]) {
      if (!current.isMain && current.payload?.text?.primary?.content) auxiliaries.set(current.laneId, current.payload.text.primary);
    }
    $('auxiliary').replaceChildren(...Array.from(auxiliaries.values(), value => {
      const row = document.createElement('p');
      localized(row, value);
      return row;
    }));
  }
  function addHistory(entry) {
    history.push(entry);
    if (history.length > 1000) history.shift();
  }
  function renderStage(animations) {
    renderer.render(stage, animations);
    audio.set('bgm', stage.bgm);
    audio.set('ambience', stage.ambience);
  }
  function applyEffects(tags, line, context) {
    const effects = (tags ?? []).map(tag => normalize(tag, line)).filter(Boolean);
    const result = reduceStage(stage, effects, context);
    if (result.hold && !matchMedia('(prefers-reduced-motion: reduce)').matches) {
      holdUntil = Math.max(holdUntil, performance.now() + result.hold * 1000);
    }
    renderStage(result.animations);
    if (skip && result.animations.length && state.timing?.canClick) renderer.finish();
    for (const fx of result.shots) {
      if (fx.name === 'voice') visibleVoice = fx;
      renderer.shot(fx);
      audio.shot(fx);
    }
  }
  function consume(next) {
    if (!next?.sessionId) return;
    const menuChanged = state?.choice?.presentationId !== next.choice?.presentationId;
    state = next;
    for (const {event, tags, line, reset, continuing, partial} of stageDeliveries(next)) {
      if (reset) {
        if (reset.sourceName === 'music.position') audio.resetClock();
        continue;
      }
      const payload = event?.payload;
      const dialogue = payload?.stepType === 0;
      const directive = payload?.stepType === 1;
      if (dialogue && event.isMain && !continuing) {
        audio.stopVoice();
        visibleVoice = undefined;
      }
      applyEffects(tags, line, {
        dialogue: dialogue && event.isMain, continuing, directive: directive && event.isMain,
        choice: Boolean(event?.choice), speakerId: payload?.speakerId, report,
      });
      if (dialogue && !partial && payload?.text?.primary?.content) {
        addHistory({name: payload.speakerName?.primary, words: payload.text, voice: visibleVoice, line});
      }
      if (!partial && event?.isMain) pendingAutoSave = true;
    }
    for (const diagnostic of next.diagnostics) {
      if (diagnostic.kind === 256 || next.status === 'Error') {
        const message = diagnostic.filePath ? diagnostic.filePath + ' · ' + diagnostic.message : diagnostic.message;
        report(next.status === 'Error' ? 'error' : 'warning', 'story.diagnostic', message, diagnostic.lineNumber);
      }
    }
    if (next.status === 'WaitingForEvaluation') {
      const request = next.evaluationRequests[0];
      if (request) fail(`No evaluator for: ${request.expression}`, 'story.condition', request.lineNumber);
    }
    if (next.status === 'Error') fail('The story stopped during execution.', 'story.runtime');
    if (next.status === 'Completed') {
      setAuto(false);
      setSkip(false);
    } else if (next.choice) {
      setSkip(false);
    }

    const lane = next.activePresentations.find(lane => lane.isMain && lane.payload?.stepType === 0);
    const retained = next.retainedPresentations.find(lane => lane.isMain && lane.payload?.stepType === 0);
    const currentText = lane?.payload ?? retained?.payload ?? null;
    const changed = currentText?.text?.primary?.content !== activeText?.text?.primary?.content;
    activeText = currentText;
    if (currentText?.presentationId !== presented || changed) {
      presented = currentText?.presentationId;
      printTime = next.timing?.phase === 'printing' ? 0 : Infinity;
      autoAt = performance.now() + 750;
    }
    if (next.presentationEvents.some(event => event.kind === 'fastForward' && event.token.presentationId === presented)) {
      printTime = Infinity;
      autoAt = performance.now() + 350;
    }
    renderText(menuChanged || next.outputEvents.some(event => event.kind !== 3));
    updateControls();
  }
  function fail(message, code = 'story.runtime', line) {
    broken = true;
    report('error', code, message, line);
  }
  function run(action) {
    if (busy) return;
    busy = true;
    Promise.resolve().then(action).catch(error => fail(error.message || String(error))).finally(() => { busy = false; });
  }
  const token = () => [state.presentationId, state.sessionId];
  function finishNow() {
    holdUntil = 0;
    renderer.finish();
  }
  function advance() {
    if (panel || busy || broken || !state || state.choice || state.status === 'Completed') return;
    run(async () => {
      if (performance.now() < holdUntil) {
        if (state.timing?.canClick) finishNow();
        return;
      }
      if (state.timing?.canClick) renderer.finish();
      consume(await session.click(...token()));
    });
  }
  function choose(option) {
    if (broken || !state?.choice?.options.some(current => current.id === option.id && current.canSelect)) return;
    run(async () => {
      const next = await session.choice(option.id, ...token());
      if (next?.presentationId !== state.presentationId) {
        addHistory({words: option.text, line: option.lineNumber});
      }
      consume(next);
    });
  }
  function updateControls() {
    const completed = state?.status === 'Completed';
    $('advance').hidden = !$('cover').hidden || !state || Boolean(state.choice) || completed;
    $('auto').disabled = completed;
    $('skip').disabled = completed;
  }
  function reset() {
    broken = false;
    history = [];
    activeText = null;
    state = undefined;
    presented = -1;
    pendingAutoSave = false;
    clockWait = undefined;
    holdUntil = 0;
    deferredTick = 0;
    visibleVoice = undefined;
    setAuto(false);
    setSkip(false);
    audio.stopShots();
    stage = initialStage();
    renderStage();
    updateControls();
  }
  async function start(entry = defaultEntry) {
    reset();
    selectedEntry = entry;
    $('cover').hidden = true;
    $('controls').hidden = false;
    closePanel();
    consume(await startStory(session, entry));
  }
  function begin() {
    if (busy) return;
    const audioReady = audio.unlock();
    run(async () => { await audioReady; await start(); });
  }
  function restore(slot) {
    const stored = loadSlot(slot);
    if (!stored || busy) return;
    const audioReady = audio.unlock();
    run(async () => {
      await audioReady;
      const previousPrimary = primary;
      const previousSecondary = secondary;
      try {
        primary = stored.primary ?? null;
        updateTitle();
        secondary = stored.secondary ?? null;
        // A temporary session verifies the snapshot before replacing the live story.
        const reading = runtime.createSession();
        const entry = stored.entry ?? defaultEntry;
        let restored;
        try {
          await startStory(reading, entry);
          restored = await reading.restoreSnapshot(stored.snapshot);
        } finally {
          reading.dispose();
        }
        reset();
        selectedEntry = entry;
        await startStory(session, entry);
        restored = await session.restoreSnapshot(stored.snapshot);
        stage = stored.stage ?? initialStage();
        stage.activeSpeaker ??= stage.portraits[stage.speakerSide]?.speaker ?? '';
        delete stage.speakerSide;
        history = stored.history ?? [];
        renderer.render(stage);
        renderer.finish();
        audio.set('bgm', stage.bgm, stored.audio?.bgm ?? 0, true);
        audio.set('ambience', stage.ambience, stored.audio?.ambience ?? 0, true);
        $('cover').hidden = true;
        $('controls').hidden = false;
        closePanel();
        consume(restored);
        printTime = Infinity;
        if (state.timing?.phase === 'printing') consume(await session.printed(...token()));
        renderText(true);
        if (restored.scriptChanged) report('warning', 'save.updated', text.updated, stored.line);
      } catch (error) {
        primary = previousPrimary;
        updateTitle();
        secondary = previousSecondary;
        report('warning', 'save.restore', error.message, stored.line);
        if (stored.section && manifest.sections?.some(section =>
          section.name === stored.section && section.filePath === stored.file) && confirm(text.chapter)) {
          await start({file: stored.file, block: stored.section});
        } else if (confirm(text.retry)) {
          await start();
        }
      }
    });
  }

  function setAuto(enabled) {
    auto = Boolean(enabled);
    $('auto').setAttribute('aria-pressed', String(auto));
  }
  function setSkip(enabled) {
    skip = Boolean(enabled);
    if (skip && state?.timing?.canClick) renderer.finish();
    $('skip').setAttribute('aria-pressed', String(skip));
  }
  function renderSaves() {
    const grid = $('saves');
    grid.replaceChildren();
    for (let slot = 0; slot <= 6; slot++) {
      const entry = loadSlot(slot);
      const row = document.createElement('div');
      row.className = 'save-row';
      const label = document.createElement('span');
      label.textContent = (slot ? String(slot) : text.auto) + ' · ' + (entry ?
        `${new Date(entry.savedAt).toLocaleString()} · ${text.line} ${entry.line} · ${entry.snippet}` : text.empty);
      const load = button(text.load, () => restore(slot));
      load.disabled = !entry;
      row.append(label, load);
      if (slot) {
        const write = button(text.save, () => run(async () => { await save(slot); renderSaves(); }));
        write.disabled = !state?.sessionId || broken || state.status === 'Completed';
        row.append(write);
      }
      grid.append(row);
    }
  }
  function renderHistory() {
    const log = $('history');
    log.replaceChildren();
    if (!history.length) log.textContent = text.noHistory;
    for (const entry of history) {
      const row = document.createElement('div');
      row.className = 'history-item';
      const name = document.createElement('strong');
      const words = document.createElement('p');
      const translation = document.createElement('p');
      translation.className = 'secondary';
      localized(name, entry.name, undefined, 'speaker');
      localized(words, entry.words.primary);
      localized(translation, entry.words.secondary);
      row.append(name, words, translation);
      if (entry.voice) row.append(button('▶ ' + text.voice, async () => { await audio.unlock(); audio.shot(entry.voice); }));
      log.append(row);
    }
  }
  function languageSelect(label, value, secondarySelect) {
    const wrapper = document.createElement('label');
    const select = document.createElement('select');
    const caption = document.createElement('span');
    caption.id = 'language-label-' + label;
    caption.textContent = text[label];
    select.setAttribute('aria-labelledby', caption.id);
    const names = new Intl.DisplayNames([uiLanguage], {type: 'language'});
    select.append(new Option(secondarySelect ? text.off : text.automatic, ''));
    for (const locale of manifest.locales) {
      let name = locale;
      try { name = names.of(locale); } catch { /* Core accepts project language labels. */ }
      select.append(new Option(name, locale));
    }
    select.value = value ?? '';
    select.onchange = () => run(async () => {
      if (secondarySelect) {
        secondary = select.value || null;
        if (state && !broken) consume(await session.setSecondaryLanguage(secondary, ...token()));
      } else {
        primary = select.value || null;
        updateTitle();
        if (state && !broken) consume(await session.setLanguage(primary, ...token()));
      }
      persist();
    });
    wrapper.append(caption, select);
    return wrapper;
  }
  function renderSettings() {
    const settings = $('settings');
    settings.replaceChildren(languageSelect('primary', primary, false), languageSelect('secondary', secondary, true));
    for (const key of ['master', 'bgm', 'ambience', 'se', 'voice', 'muted']) {
      const label = document.createElement('label');
      const input = document.createElement('input');
      input.type = key === 'muted' ? 'checkbox' : 'range';
      input.min = '0';
      input.max = '1';
      input.step = '.01';
      if (key === 'muted') input.checked = levels[key];
      else input.value = levels[key];
      input.oninput = () => {
        levels[key] = key === 'muted' ? input.checked : Number(input.value);
        audio.volume(levels);
        persist();
      };
      label.append(text[key], input);
      settings.append(label);
    }
    const shortcutLabel = document.createElement('label');
    const shortcutInput = document.createElement('input');
    shortcutInput.type = 'checkbox';
    shortcutInput.checked = shortcuts;
    shortcutInput.oninput = () => {
      shortcuts = shortcutInput.checked;
      persist();
    };
    shortcutLabel.append(text.shortcuts, shortcutInput);
    settings.append(shortcutLabel);
  }
  function showPanel(name) {
    if (!panel) panelOpenedAt = performance.now();
    panel = name;
    $('panel').hidden = false;
    for (const id of ['saves', 'history', 'settings']) $(id).hidden = id !== name;
    if (name === 'saves') renderSaves();
    if (name === 'settings') renderSettings();
    if (name === 'history') renderHistory();
    $('panel').scrollTop = name === 'history' ? $('panel').scrollHeight : 0;
    $('close-panel').focus();
  }
  function closePanel() {
    if (panel) autoAt += performance.now() - panelOpenedAt;
    panel = '';
    $('panel').hidden = true;
  }

  $('continue').hidden = !loadSlot(0);
  $('start').onclick = begin;
  $('continue').onclick = () => restore(0);
  $('advance').onclick = advance;
  $('auto').onclick = () => { if (state?.status !== 'Completed') setAuto(!auto); };
  $('skip').onclick = () => { if (state?.status !== 'Completed') setSkip(!skip && !state?.choice); };
  $('close-panel').onclick = closePanel;
  const syncFullscreen = () => $('fullscreen').setAttribute('aria-pressed', String(Boolean(document.fullscreenElement)));
  document.addEventListener('fullscreenchange', syncFullscreen);
  syncFullscreen();
  $('fullscreen').onclick = () => {
    const operation = document.fullscreenElement ? document.exitFullscreen() : player.requestFullscreen?.();
    operation?.catch(error => report('warning', 'view.fullscreen', error.message));
  };
  document.querySelectorAll('[data-panel]').forEach(element => { element.onclick = () => showPanel(element.dataset.panel); });
  $('controls').hidden = true;
  const settings = button(text.settings, () => showPanel('settings'));
  $('opening').append(settings);
  player.onclick = event => {
    if (event.target.closest('button, select, input, #panel, #cover, #diagnostics')) return;
    if (player.classList.contains('ui-hidden')) player.classList.remove('ui-hidden');
    else advance();
  };
  player.oncontextmenu = event => {
    if (!state || panel || event.target.closest('#diagnostics')) return;
    event.preventDefault();
    player.classList.toggle('ui-hidden');
  };
  player.addEventListener('wheel', event => {
    if (!state || event.target.closest('#diagnostics')) return;
    if (!panel && event.deltaY < 0) { event.preventDefault(); showPanel('history'); }
    else if (panel === 'history' && event.deltaY > 0 &&
      $('panel').scrollTop + $('panel').clientHeight >= $('panel').scrollHeight - 1) closePanel();
  }, {passive: false});
  document.addEventListener('keydown', event => {
    if (event.code === 'Space' && !panel && state && player.classList.contains('ui-hidden')) {
      event.preventDefault();
      player.classList.remove('ui-hidden');
      return;
    }
    if (event.target.closest('button, input, select') && event.key !== 'Escape') return;
    const unmodified = !event.ctrlKey && !event.metaKey && !event.altKey;
    if (event.key === 'Escape' && panel) closePanel();
    else if (shortcuts && unmodified && event.key.toLowerCase() === 'l' && state) panel === 'history' ? closePanel() : showPanel('history');
    else if (shortcuts && unmodified && event.key.toLowerCase() === 'h' && state) player.classList.toggle('ui-hidden');
    else if (event.code === 'Space' && !panel && state) { event.preventDefault(); advance(); }
  });

  function frame(now) {
    requestAnimationFrame(frame);
    const elapsed = Math.min(.25, (now - (lastTime ?? now)) / 1000);
    lastTime = now;
    if (!state || busy || broken || panel || !elapsed || !state.sessionId) return;
    const clockGate = state.pendingClockGates.find(gate => gate.sourceName === 'music.position');
    if (clockGate && audio.unavailable()) {
      fail(`Music is unavailable for the clock at ${clockGate.position}s.`, 'story.music-clock', clockGate.lineNumber);
      return;
    }
    if (clockGate && audio.time('bgm') === null) {
      if (clockWait?.line !== clockGate.lineNumber) clockWait = {line: clockGate.lineNumber, since: now};
      if (now - clockWait.since > 2000) {
        report('warning', 'story.music-clock-wait', `Waiting for music.position at ${clockGate.position}s.`, clockGate.lineNumber);
      }
    } else clockWait = undefined;
    if (activeText && Number.isFinite(printTime)) {
      printTime += elapsed * (skip ? 500 : 34);
      renderText(false);
    }
    run(async () => {
      if (activeText && Number.isFinite(printTime) &&
        printTime >= Array.from(activeText.text?.primary?.content ?? '').length) {
        printTime = Infinity;
        if (state.timing?.phase === 'printing') consume(await session.printed(...token()));
        autoAt = now + (skip ? 100 : 600);
        renderText(false);
      }
      if (now < holdUntil) {
        deferredTick += elapsed;
      } else if (!broken) {
        const positions = {'music.position': audio.time('bgm')};
        const tick = elapsed + deferredTick;
        deferredTick = 0;
        if ((auto || skip) && !state.choice && state.timing?.phase !== 'printing' &&
            state.timing?.canClick && now >= autoAt) {
          if (skip) renderer.finish();
          consume(await session.click(...token()));
        } else if (state.status !== 'Completed' || state.hasPendingDisplayLifetime) {
          consume(await session.tick(tick, state.sessionId, positions));
        }
      }
      if (pendingAutoSave && !broken) {
        pendingAutoSave = false;
        await save(0);
      }
    });
  }
  player.hidden = false;
  requestAnimationFrame(frame);
}

boot().catch(error => {
  $('fatal').textContent = '[player.startup] ' + error.message;
  $('fatal').hidden = false;
  console.error(error);
});
