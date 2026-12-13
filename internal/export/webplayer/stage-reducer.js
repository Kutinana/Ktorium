const sides = ['left', 'center', 'right'];
const colors = {
  none: '#000000', night: '#162347', sunset: '#C85A28', sepia: '#704214',
  dim: '#000000', black: '#000000', white: '#FFFFFF', red: '#D93838',
};
const empty = (seconds = 0) => ({seconds, id: '', volume: 1, loop: false, paused: false});

export function initialStage() {
  return {
    bg: {id: ''}, cg: {id: ''}, pan: null, portraits: {}, portraitExit: {},
    speakerSide: '', camera: {scale: 100, x: 50, y: 50, seconds: 0},
    tint: {opacity: 0}, mask: {opacity: 0}, hidden: false, uiSeconds: 0,
    bgm: empty(), ambience: empty(),
  };
}

export function stageTags(definitions, report) {
  const tags = new Map(definitions.map(tag => [tag.name.toLowerCase(), tag]));
  return (tag, line) => {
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
      let value = values.get(key) ?? param.default;
      if (key === 'from' && effect.transition !== 'wipe') continue;
      if (value === undefined && !param.required) continue;
      if (typeof value !== param.type || (param.type === 'number' &&
          (!Number.isFinite(value) || value < (param.min ?? -Infinity) || value > (param.max ?? Infinity)))) {
        return invalid(`invalid "${param.name}"`);
      }
      if (typeof value === 'string') {
        if (!value.trim()) return invalid(`empty "${param.name}"`);
        if (key !== 'id' && key !== 'track') {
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

export function reduceStage(stage, effects, {dialogue = false, choice = false, speaker = false, directive = false, continuing = false} = {}) {
  const shots = [];
  let hold = 0;
  stage.portraitExit = {};
  if (!continuing && (dialogue || (directive && effects.some(fx => fx.name === 'portrait')))) {
    stage.portraits = {};
    stage.speakerSide = '';
  }
  if (choice && stage.hidden) {
    stage.hidden = false;
    stage.uiSeconds = .25;
  }
  for (const fx of effects) {
    if (fx.name === 'portrait' && (dialogue || directive)) {
      if (fx.id.toLowerCase() === 'none') delete stage.portraits[fx.side];
      else stage.portraits[fx.side] = {...fx, expression: ''};
      delete stage.portraitExit[fx.side];
    }
    if (fx.name === 'portraitclear') {
      for (const side of fx.side === 'all' ? sides : [fx.side]) {
        delete stage.portraits[side];
        stage.portraitExit[side] = fx.seconds;
      }
    }
  }
  if (dialogue) {
    const occupied = sides.filter(side => stage.portraits[side]);
    stage.speakerSide = speaker && occupied.length === 1 ? occupied[0] : '';
  }
  if (!stage.portraits[stage.speakerSide]) stage.speakerSide = '';
  for (const fx of effects) {
    const side = fx.side === 'current' ? stage.speakerSide : fx.side;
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
        if (stage.portraits[side]) {
          stage.portraits[side].expression = fx.id;
          stage.portraits[side].expressionLine = fx.line;
        }
        break;
      case 'portraitmotion': if (stage.portraits[side]) shots.push({...fx, side}); break;
      case 'tint':
        stage.tint = fx.color === 'none' ? {...stage.tint, opacity: 0, seconds: fx.seconds} : overlay(fx, fx.opacity);
        break;
      case 'fadeout': stage.mask = overlay(fx, 1); break;
      case 'fadein': stage.mask = {...stage.mask, opacity: 0, seconds: fx.seconds}; break;
      case 'hideui':
      case 'showui': stage.hidden = fx.name === 'hideui'; stage.uiSeconds = fx.seconds; break;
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
  return {shots, hold};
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
