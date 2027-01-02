const sides = ['left', 'center', 'right'];
const colors = {
  none: '#000000', night: '#162347', sunset: '#C85A28', sepia: '#704214',
  dim: '#000000', black: '#000000', white: '#FFFFFF', red: '#D93838',
};
const empty = (seconds = 0) => ({seconds, id: '', volume: 1, loop: false, paused: false});

const scalar = value => typeof value === 'string' || typeof value === 'boolean' || Number.isFinite(value);

// Matches the bridge's D26 data shape. A nested value is never a dispatched tag.
function parameterized(value) {
  if (!value || typeof value.name !== 'string' || !value.name ||
      !Array.isArray(value.positionalArgs) || !value.positionalArgs.every(scalar) ||
      !value.namedArgs || typeof value.namedArgs !== 'object' || Array.isArray(value.namedArgs)) return false;
  const keys = new Set();
  for (const [name, arg] of Object.entries(value.namedArgs)) {
    const key = name.toLowerCase();
    if (!key || keys.has(key) || !scalar(arg)) return false;
    keys.add(key);
  }
  return true;
}

const easings = ['linear', 'easeIn', 'easeOut', 'easeInOut'];
const directions = ['top', 'bottom', 'left', 'right'];
const fold = value => typeof value === 'string' ? value.toLowerCase() : '';
const unit = value => Number.isFinite(value) && value >= 0 && value <= 1;

// Keep preset arguments local. The same "from" denotes an opacity, scale or direction.
export function animationPreset(value, entering, ui, warn) {
  if (typeof value !== 'string' && !parameterized(value)) return null;
  const raw = typeof value === 'string' ? {name: value, positionalArgs: [], namedArgs: {}} : value;
  const name = fold(raw.name);
  if (!name.trim() || raw.positionalArgs.length) return null;
  const args = new Map(Object.entries(raw.namedArgs).map(([key, arg]) => [key.toLowerCase(), arg]));
  const get = (key, fallback) => {
    const result = args.get(key) ?? fallback;
    args.delete(key);
    return result;
  };
  const seconds = ui || !entering ? .25 : .3;
  if (name === 'instant') return args.size ? null : {entering, name, seconds: 0};
  if (!['fade', 'scale', 'slide', 'jump'].includes(name)) {
    warn?.(`unsupported animation "${raw.name}", using fade`);
    return {entering, name: 'fade', seconds, easing: 'easeInOut', from: entering ? 0 : 1, to: entering ? 1 : 0, custom: raw};
  }
  const easing = fold(get('easing', 'easeInOut'));
  const animation = {entering, name, seconds: get('seconds', seconds), easing: easings.find(e => fold(e) === easing)};
  if (!Number.isFinite(animation.seconds) || animation.seconds < 0 || !animation.easing) return null;
  if (name === 'fade' || name === 'scale') {
    const start = name === 'scale' ? .9 : 0;
    animation.from = get('from', entering ? start : 1);
    animation.to = get('to', entering ? 1 : start);
    const valid = name === 'fade' ? unit : v => Number.isFinite(v) && v > 0;
    if (!valid(animation.from) || !valid(animation.to)) return null;
  } else {
    animation.direction = fold(get(entering ? 'from' : 'to', 'bottom'));
    if (!directions.includes(animation.direction)) return null;
    if (name === 'jump') {
      animation.height = get('height', .04);
      if (!unit(animation.height)) return null;
    }
  }
  return args.size ? null : animation;
}

export function initialStage() {
  return {
    bg: {id: ''}, cg: {id: ''}, pan: null, portraits: {}, portraitExit: {},
    activeSpeaker: '', camera: {scale: 100, x: 50, y: 50, seconds: 0},
    tint: {opacity: 0}, mask: {opacity: 0}, hidden: false, uiSeconds: 0,
    bgm: empty(), ambience: empty(),
  };
}

// Projects may map a custom D26 value to a standard preset. Resolve only once
// and validate the result before calculating any persistent endpoints.
export function stageTags(definitions, report, resolvePreset) {
  const tags = new Map(definitions.map(tag => [tag.name.toLowerCase(), tag]));
  return function normalize(tag, line) {
    line = tag.line ?? line;
    const name = tag.name.toLowerCase();
    const definition = tags.get(name);
    if (!definition) return null;
    const params = definition.params ?? [];
    const positional = params.filter(param => param.positional);
    const values = new Map();
    const invalid = detail => {
      report('warning', 'stage.invalid-argument', `.${tag.name}: ${detail}`, line);
      return null;
    };
    if (tag.duplicate) return invalid(`repeated argument "${tag.duplicate}"`);
    for (const [index, value] of (tag.positionalArgs ?? []).entries()) {
      if (!positional[index]) return invalid('too many positional arguments');
      values.set(positional[index].name.toLowerCase(), value);
    }
    for (const [key, value] of Object.entries(tag.namedArgs ?? {})) {
      const field = key.toLowerCase();
      if (values.has(field) || !params.some(param => param.name.toLowerCase() === field)) {
        return invalid(`unknown or repeated argument "${key}"`);
      }
      values.set(field, value);
    }
    const effect = {name, line, oneShot: Boolean(definition.oneShot)};
    for (const param of params) {
      const key = param.name.toLowerCase();
      let value = values.has(key) ? values.get(key) : param.default;
      if (name === 'bg' && key === 'from' && effect.transition !== 'wipe') continue;
      if (value === undefined && !param.required) continue;
      if (param.type === 'parameterized' || param.type === 'any') {
        if (!(param.type === 'any' && scalar(value)) && !parameterized(value)) return invalid(`invalid "${param.name}"`);
        effect[key] = value;
        continue;
      }
      if (typeof value !== param.type || (param.type === 'number' &&
          (!Number.isFinite(value) || value < (param.min ?? -Infinity) || value > (param.max ?? Infinity)))) {
        return invalid(`invalid "${param.name}"`);
      }
      if (typeof value === 'string') {
        if (!value.trim()) return invalid(`empty "${param.name}"`);
        if (key !== 'id' && key !== 'track' && key !== 'speaker') {
          value = value.toLowerCase();
          if (param.enum && !param.enum.includes(value) && !(key === 'color' && /^#[0-9a-f]{6}$/.test(value))) {
            return invalid(`invalid "${param.name}"`);
          }
        }
      }
      effect[key] = value;
    }
    if (name === 'bg') effect.seconds ??= effect.transition === 'fade' ? 0.5 : 1;
    if (name === 'cg' && effect.id.toLowerCase() === 'none') {
      effect.transition = 'fade';
      if (!values.has('seconds')) effect.seconds = 0.5;
    }
    const portrait = name === 'portraitenter' || name === 'portraitexit';
    const ui = name === 'showui' || name === 'hideui';
    if (portrait || (ui && values.has('animation'))) {
      if (ui && values.has('seconds')) return invalid('choose either "animation" or "seconds"');
      const entering = name === 'portraitenter' || name === 'showui';
      effect.animation = animationPreset(effect.animation ?? 'fade', entering, ui);
      if (!effect.animation) return invalid('invalid animation preset arguments');
      if (resolvePreset && effect.animation.custom) {
        let resolved;
        try {
          resolved = resolvePreset(effect.animation.custom, {entering, ui, tag: name, line});
        } catch (error) {
          return invalid(`project animation "${effect.animation.custom.name}" failed: ${error}`);
        }
        if (resolved != null) {
          effect.animation = animationPreset(resolved, entering, ui);
          if (!effect.animation || effect.animation.custom) return invalid('expected a standard animation preset');
        }
      }
      effect.seconds = effect.animation.seconds;
    }
    if (name === 'portraitenter') {
      const source = tag.speakerPortrait;
      if (source && fold(source.name) !== 'portrait') return invalid('invalid speaker portrait');
      if (!source && !effect.id) return invalid('missing id and speaker portrait');
      // Entry consumes portrait and expression defaults without executing other speaker tags.
      const base = source ? normalize(source, line) : normalize({name: 'portrait', namedArgs: {id: effect.id}}, line);
      if (!base) return null;
      const id = effect.id ?? base.id;
      if (fold(id) === 'none') return invalid('missing portrait');
      effect.portrait = {...base, id, side: effect.side ?? base.side, speaker: effect.speaker, expression: tag.speakerExpression ?? ''};
      if (tag.speakerExpression) effect.portrait.defaultExpression = tag.speakerExpression;
      if (base.id !== id) effect.portrait.defaultId = base.id;
      effect.portrait.opacity = effect.animation.name === 'fade' ? effect.animation.to : 1;
      if (effect.animation.name === 'scale') effect.portrait.scale *= effect.animation.to;
      if (!Number.isFinite(effect.portrait.scale)) return invalid('non-finite portrait scale');
    }
    return effect;
  };
}

const image = (id, fx) => ({
  id: id?.toLowerCase() === 'none' ? '' : id ?? '',
  line: fx.line, seconds: fx.seconds, transition: fx.transition ?? 'fade', from: fx.from ?? 'left',
});
const overlay = (fx, opacity) => ({
  color: colors[fx.color] ?? fx.color, opacity, seconds: fx.seconds, coverUI: fx.coverui ?? false,
});

export function reduceStage(stage, effects, {
  dialogue = false, choice = false, speakerId, directive = false, continuing = false, report,
} = {}) {
  const shots = [];
  const animations = new Map();
  function schedule(target, animation) {
    animations.delete(target);
    if (animation) animations.set(target, {...animation, target});
  }
  let hold = 0;
  if (dialogue || directive || choice) stage.activeSpeaker = dialogue ? speakerId ?? '' : '';
  stage.portraitExit = {};
  if (!continuing && (dialogue || (directive && effects.some(fx => fx.name === 'portrait')))) {
    for (const side of sides) {
      const item = stage.portraits[side];
      if (!item?.speaker) delete stage.portraits[side];
      else if (dialogue && item.speaker === speakerId) {
        item.expression = item.defaultExpression ?? '';
        delete item.expressionLine;
      }
    }
  }
  if (choice && stage.hidden) {
    stage.hidden = false;
    stage.uiSeconds = .25;
    stage.uiOpacity = stage.uiScale = 1;
  }
  const resident = id => id && sides.find(side => stage.portraits[side]?.speaker === id);
  for (const fx of effects) {
    if (!directive && (fx.name === 'portraitenter' || fx.name === 'portraitexit')) {
      report?.('warning', 'stage.invalid-argument', `.${fx.name} requires a Main directive`, fx.line);
      continue;
    }
    if (fx.animation?.custom) {
      report?.('warning', 'stage.unknown-animation', `.${fx.name}: unsupported animation "${fx.animation.custom.name}", using fade`, fx.line);
    }
    if (fx.name === 'portraitenter') {
      const item = {...fx.portrait};
      const old = resident(fx.speaker);
      if (old) {
        const previous = stage.portraits[old];
        item.expression = previous.expression;
        if (previous.expressionLine != null) item.expressionLine = previous.expressionLine;
        delete stage.portraits[old];
        delete stage.portraitExit[old];
        schedule(old);
      }
      stage.portraits[item.side] = item;
      delete stage.portraitExit[item.side];
      schedule(item.side, fx.animation);
    } else if (fx.name === 'portraitexit') {
      for (const side of sides) {
        const id = stage.portraits[side]?.speaker;
        if (!id || (fx.speaker && fx.speaker !== id)) continue;
        delete stage.portraits[side];
        stage.portraitExit[side] = fx.animation.seconds;
        schedule(side, fx.animation);
      }
    } else if (fx.name === 'portrait' && (dialogue || directive)) {
      const active = stage.portraits[resident(speakerId)];
      if (stage.portraits[fx.side]?.speaker || (active && (active.id === fx.id || active.defaultId === fx.id))) continue;
      if (fx.id.toLowerCase() === 'none') delete stage.portraits[fx.side];
      else stage.portraits[fx.side] = {...fx, expression: ''};
      delete stage.portraitExit[fx.side];
      schedule(fx.side);
    } else if (fx.name === 'portraitclear') {
      for (const side of fx.side === 'all' ? sides : [fx.side]) {
        delete stage.portraits[side];
        stage.portraitExit[side] = fx.seconds;
        schedule(side);
      }
    }
  }
  const occupied = sides.filter(side => stage.portraits[side]);
  const single = occupied.length === 1 && !stage.portraits[occupied[0]].speaker;
  for (const fx of effects) {
    if (directive && ['bg', 'bgclear', 'cg', 'cgclear', 'fadein', 'fadeout'].includes(fx.name)) {
      hold = Math.max(hold, fx.seconds);
    }
    switch (fx.name) {
      case 'bg':
      case 'bgclear': stage.bg = image(fx.id, fx); stage.pan = null; break;
      case 'bgpan':
        if (stage.bg.id) {
          stage.pan = fx.direction === 'none'
            ? {direction: '', seconds: 0, ...stage.pan, stopped: true}
            : {direction: fx.direction, seconds: fx.seconds, stopped: false};
        }
        break;
      case 'cg':
      case 'cgclear': stage.cg = image(fx.id, fx); break;
      case 'expression':
      case 'portraitmotion': {
        const id = fx.speaker ?? (dialogue ? speakerId : '');
        const side = resident(id) || (id && dialogue && id === speakerId && single ? occupied[0] : '');
        if (!side) {
          report?.('warning', 'stage.invalid-argument', `.${fx.name}: no portrait for speaker "${id ?? ''}"`, fx.line);
        } else if (fx.name === 'expression') {
          stage.portraits[side].expression = fx.id;
          stage.portraits[side].expressionLine = fx.line;
        } else shots.push({...fx, speaker: id, side});
        break;
      }
      case 'tint':
        stage.tint = fx.color === 'none' ? {...stage.tint, opacity: 0, seconds: fx.seconds} : overlay(fx, fx.opacity);
        break;
      case 'fadeout': stage.mask = overlay(fx, 1); break;
      case 'fadein': stage.mask = {...stage.mask, opacity: 0, seconds: fx.seconds}; break;
      case 'hideui':
      case 'showui':
        stage.hidden = fx.name === 'hideui';
        stage.uiSeconds = fx.seconds;
        if (!stage.hidden) {
          stage.uiOpacity = fx.animation?.name === 'fade' ? fx.animation.to : 1;
          stage.uiScale = fx.animation?.name === 'scale' ? fx.animation.to : 1;
        }
        schedule('ui', fx.animation);
        break;
      case 'camerazoom': stage.camera = fx; break;
      case 'playbgm':
        stage.bgm = {...empty(stage.bgm.id !== fx.track ? .3 : 0), ...fx, id: fx.track}; break;
      case 'setbgmvolume':
        if (stage.bgm.id) stage.bgm = {...stage.bgm, volume: fx.volume, seconds: fx.seconds}; break;
      case 'pausebgm': if (stage.bgm.id) stage.bgm = {...stage.bgm, paused: true}; break;
      case 'stopbgm': stage.bgm = empty(fx.seconds); break;
      case 'playambience': stage.ambience = {...empty(), ...fx, id: fx.track, loop: true}; break;
      case 'stopambience': stage.ambience = empty(fx.seconds); break;
      default: if (fx.oneShot) shots.push(fx);
    }
  }
  return {shots, hold, animations: [...animations.values()]};
}

export function assetResolver(manifest, report, root = document.baseURI) {
  function candidates(kind, id) {
    const files = Object.hasOwn(manifest.assetMap[kind] ?? {}, id) ? manifest.assetMap[kind][id] : [];
    return files.map(file => new URL('assets/' + file.split('/').map(encodeURIComponent).join('/'), root).href);
  }
  return stageAssets(candidates, report);
}

export function stageAssets(candidates, report) {
  function portrait(item, unusable) {
    if (item.expression) {
      const stem = item.id.replace(/\.[^/.]+$/, '');
      const identifiers = [stem + '_' + item.expression, stem + '/' + item.expression, item.expression, item.id];
      for (const [index, id] of identifiers.entries()) {
        const url = candidates('portrait', id).find(candidate => !unusable.has(candidate));
        if (!url) continue;
        if (index > 0) report('warning', 'portrait.expression-fallback',
          `"${item.id}" / "${item.expression}" → "${id}"`, item.expressionLine);
        return url;
      }
      report('warning', 'portrait.expression-fallback',
        `"${item.id}" / "${item.expression}" has no usable image.`, item.expressionLine);
    }
    return candidates('portrait', item.id).find(candidate => !unusable.has(candidate));
  }
  return {candidates, portrait};
}
