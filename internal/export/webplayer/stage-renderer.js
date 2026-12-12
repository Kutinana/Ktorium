const positions = {left: 22, center: 50, right: 78};
const panPosition = {left: '100% 50%', right: '0% 50%', up: '50% 100%', down: '50% 0%'};
const wipe = {left: 'inset(0 100% 0 0)', right: 'inset(0 0 0 100%)',
  up: 'inset(100% 0 0 0)', down: 'inset(0 0 100% 0)'};

export function stageRenderer(root, assets, report) {
  const part = name => root.querySelector('[data-stage="' + name + '"]');
  const images = new Map();
  const transitions = new Set();
  const unusable = new Set();
  const motion = matchMedia('(prefers-reduced-motion: reduce)');
  const camera = part('camera');
  const world = part('world');
  let pan;
  let panKey;
  let visibleStage;
  function animate(element, frames, seconds, easing = 'ease', finishable = true) {
    if (motion.matches || !seconds) return null;
    const animation = element.animate(frames, {duration: seconds * 1000, easing});
    if (finishable) {
      transitions.add(animation);
      animation.finished.catch(() => {}).finally(() => transitions.delete(animation));
    }
    return animation;
  }
  function finish() {
    for (const animation of transitions) if (animation.playState !== 'idle') animation.finish();
    for (const animation of root.getAnimations({subtree: true})) {
      if ('transitionProperty' in animation) animation.finish();
    }
  }
  function cutAnimation(element, frames, cut) {
    const animation = animate(element, frames, cut.seconds, 'linear');
    if (cut.start !== null) animation.startTime = cut.start;
    return animation;
  }
  function switchAtMidpoint(element, from, to, cut) {
    return cutAnimation(element, [
      {opacity: from, offset: 0, easing: 'step-end'},
      {opacity: to, offset: .5},
      {opacity: to, offset: 1},
    ], cut);
  }
  function removeAfter(element, animation) {
    if (animation) animation.finished.then(() => element.remove(), () => element.remove());
    else element.remove();
  }
  function picture(layer, url, visual, placement = {}, cut = null) {
    const element = part(layer);
    let current = images.get(layer);
    const movesUnderCurtain = cut && current &&
      Object.keys(placement).some(key => placement[key] !== current.placement[key]);
    if (!current || current.url !== url || current.id !== visual.id || movesUnderCurtain) {
      const previous = current?.image;
      const image = document.createElement(url ? 'img' : 'span');
      if (url) {
        image.alt = '';
        image.addEventListener('error', () => {
          unusable.add(url);
          report('warning', 'asset.image-load', url, visual.expressionLine ?? visual.line);
          render(visibleStage);
        }, {once: true});
        image.src = url;
      } else if (visual.id) {
        image.className = 'ktory-placeholder';
        image.textContent = visual.id;
        report('warning', 'asset.image-missing', visual.id, visual.line);
      }
      element.replaceChildren(...(previous ? [previous] : []), image);
      if (previous) {
        if (cut) {
          previous.style.opacity = '0';
          removeAfter(previous, switchAtMidpoint(previous, 1, 0, cut));
        } else {
          removeAfter(previous, visual.transition === 'fade' ?
            animate(previous, [{opacity: 1}, {opacity: 0}], visual.seconds) : null);
        }
      }
      if (cut) {
        switchAtMidpoint(image, 0, 1, cut);
      } else if (visual.transition === 'wipe') {
        animate(image, [{clipPath: wipe[visual.from]}, {clipPath: 'inset(0)'}], visual.seconds);
      } else if (visual.transition === 'fade') {
        animate(image, [{opacity: 0}, {opacity: 1}], visual.seconds);
      }
      current = {url, id: visual.id, image, placement};
      images.set(layer, current);
    }
    current.placement = placement;
    Object.assign(current.image.style, placement);
    return current.image;
  }
  function layerOverlay(element, state) {
    element.style.transitionDuration = (motion.matches ? 0 : state.seconds ?? 0) + 's';
    element.style.opacity = state.opacity;
    if (state.color) element.style.background = state.color;
  }
  function startCurtain(layer, visual) {
    if (motion.matches || (images.get(layer)?.id ?? '') === visual.id || !(visual.seconds > 0) ||
        (visual.transition !== 'black' && visual.transition !== 'white')) return null;
    const curtain = part(layer + '-curtain');
    for (const animation of curtain.getAnimations()) animation.cancel();
    const cut = {seconds: visual.seconds, start: document.timeline.currentTime};
    curtain.style.background = visual.transition;
    cutAnimation(curtain, [
      {opacity: 0, offset: 0, easing: 'ease-in-out'},
      {opacity: 1, offset: .5, easing: 'ease-in-out'},
      {opacity: 0, offset: 1},
    ], cut);
    return cut;
  }
  function render(stage) {
    visibleStage = stage;
    const bgCut = startCurtain('bg', stage.bg);
    const cgCut = startCurtain('cg', stage.cg);
    const portraitCut = cgCut ?? bgCut;
    const available = (kind, id) => assets.candidates(kind, id).find(url => !unusable.has(url));
    const outgoingBg = images.get('bg')?.image;
    const bg = picture('bg', available('background', stage.bg.id), stage.bg, {}, bgCut);
    picture('cg', available('cg', stage.cg.id), stage.cg, {}, cgCut);
    const key = JSON.stringify([stage.bg.id, stage.pan]);
    if (key !== panKey) {
      if (stage.pan?.stopped || stage.pan?.direction === 'none') pan?.pause();
      else {
        if (bgCut && outgoingBg && outgoingBg !== bg && pan?.effect?.target === outgoingBg) {
          outgoingBg.style.objectPosition = getComputedStyle(outgoingBg).objectPosition;
        }
        pan?.cancel();
        const end = panPosition[stage.pan?.direction];
        if (end) {
          bg.style.objectPosition = end;
          pan = animate(bg, [{objectPosition: panPosition[
            {left: 'right', right: 'left', up: 'down', down: 'up'}[stage.pan.direction]
          ]}, {objectPosition: end}], stage.pan.seconds, 'linear', false);
          if (motion.matches) bg.style.objectPosition = '50% 50%';
        } else bg.style.objectPosition = '50% 50%';
      }
      panKey = key;
    }
    for (const side of Object.keys(positions)) {
      const item = stage.cg.id ? null : stage.portraits[side];
      if (!item) {
        picture(side, undefined, {id: '', seconds: stage.portraitExit?.[side] ?? .25, transition: 'fade'}, {}, portraitCut);
        continue;
      }
      picture(side, assets.portrait(item, unusable), {...item, seconds: .2, transition: 'fade'}, {
        left: (positions[side] + item.x) + '%', top: (4 + item.y) + '%',
        height: 1.6 * item.scale + '%', transform: `translateX(-50%) scaleX(${item.flip ? -1 : 1})`,
        filter: stage.speakerSide && stage.speakerSide !== side ? 'brightness(.8)' : '',
      }, portraitCut);
    }
    camera.style.transitionDuration = (motion.matches ? 0 : stage.camera.seconds) + 's';
    camera.style.transformOrigin = `${stage.camera.x}% ${stage.camera.y}%`;
    camera.style.transform = `scale(${stage.camera.scale / 100})`;
    layerOverlay(part('tint'), stage.tint);
    layerOverlay(part('mask'), {...stage.mask, opacity: stage.mask.coverUI ? 0 : stage.mask.opacity});
    layerOverlay(part('cover'), {...stage.mask, opacity: stage.mask.coverUI ? stage.mask.opacity : 0});
    layerOverlay(part('dialogue'), {opacity: stage.hidden ? 0 : 1, seconds: stage.uiSeconds});
    part('dialogue').inert = stage.hidden;
  }
  function shot(fx) {
    switch (fx.name) {
      case 'flash': {
        const element = part('flash');
        element.style.background = fx.color === 'red' ? '#D93838' : fx.color;
        animate(element, [{opacity: 1}, {opacity: 0}], fx.seconds);
        break;
      }
      case 'shake': {
        const amount = fx.strength * 4;
        animate(world, [{transform: `translate(${amount}%, ${amount}%)`},
          {transform: `translate(${-amount / 2}%, ${amount / 3}%)`}, {transform: 'none'}], fx.seconds);
        break;
      }
      case 'portraitmotion': {
        const element = part(fx.side);
        const move = {hop: 'translateY(-4%)', nod: 'translateY(3%)',
          shiver: 'translateX(1%)', flinch: 'translateX(-2%)'}[fx.motion];
        animate(element, [{transform: 'none'}, {transform: move}, {transform: 'none'}], fx.seconds);
        break;
      }
    }
  }
  return {render, shot, finish};
}
