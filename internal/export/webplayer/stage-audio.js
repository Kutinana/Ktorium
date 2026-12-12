const mediaType = {ogg: 'audio/ogg', mp3: 'audio/mpeg', wav: 'audio/wav', m4a: 'audio/mp4',
  aac: 'audio/aac', flac: 'audio/flac'};

export function stageAudio(assets, report) {
  const channels = new Map();
  const shots = new Set();
  const fading = new Map();
  const levels = {master: 1, bgm: 1, ambience: 1, se: 1, voice: 1, muted: false};
  let context;
  let gains;
  let enabled = false;

  async function unlock() {
    try {
      if (!context) {
        const Constructor = window.AudioContext ?? window.webkitAudioContext;
        context = new Constructor();
        gains = Object.fromEntries(['master', 'bgm', 'ambience', 'se', 'voice'].map(name => [name, context.createGain()]));
        gains.master.connect(context.destination);
        for (const name of ['bgm', 'ambience', 'se', 'voice']) gains[name].connect(gains.master);
        volume(levels);
      }
      await context.resume();
      if (enabled || context.state !== 'running') return;
      enabled = true;
      for (const [group, sound] of channels) {
        if (!sound.gain) {
          const value = sound.media.volume;
          connect(sound, group);
          sound.media.volume = 1;
          gain(sound, value, 0);
        }
        if (!sound.fx.paused) play(sound);
      }
    } catch (error) {
      report('warning', 'audio.unlock', String(error));
    }
  }
  function volume(next) {
    Object.assign(levels, next);
    if (gains) for (const [name, node] of Object.entries(gains)) {
      node.gain.value = name === 'master' && levels.muted ? 0 : levels[name];
    }
  }
  function gain(sound, value, seconds, start = sound.gain?.gain.value) {
    if (!sound.gain) {
      sound.media.volume = value;
      return;
    }
    const now = context.currentTime;
    const parameter = sound.gain.gain;
    parameter.cancelScheduledValues(now);
    parameter.setValueAtTime(seconds ? start : value, now);
    if (seconds) parameter.linearRampToValueAtTime(value, now + seconds);
  }
  function stop(sound, seconds = 0) {
    if (!sound || sound.disposed) return;
    sound.disposed = true;
    const cleanup = () => {
      clearTimeout(fading.get(sound)?.timer);
      fading.delete(sound);
      sound.media.pause();
      sound.media.removeAttribute('src');
      sound.media.load();
      sound.source?.disconnect();
      sound.gain?.disconnect();
      shots.delete(sound);
    };
    if (seconds && !sound.media.paused) {
      gain(sound, 0, seconds);
      fading.set(sound, {cleanup, timer: setTimeout(cleanup, seconds * 1000)});
    } else cleanup();
  }
  function connect(sound, group) {
    sound.source = context.createMediaElementSource(sound.media);
    sound.gain = context.createGain();
    sound.source.connect(sound.gain);
    sound.gain.connect(gains[group]);
  }
  function create(group, fx, position = 0, fadeIn = 0) {
    const media = new Audio();
    media.preload = 'auto';
    media.loop = Boolean(fx.loop);
    const files = assets.candidates(group === 'se' ? 'sound' : group === 'bgm' ? 'music' : group, fx.id);
    const sound = {media, fx, position, fadeIn, files, index: 0, failed: false, disposed: false};
    if (context && gains) connect(sound, group);
    gain(sound, fadeIn ? 0 : fx.volume, 0);
    if (fadeIn) {
      media.addEventListener('playing', () => {
        if (sound.disposed) return;
        sound.fadeIn = 0;
        gain(sound, sound.fx.volume, fadeIn, 0);
      }, {once: true});
    }
    function tryNext() {
      if (sound.disposed) return;
      while (sound.index < files.length) {
        const url = files[sound.index++];
        const extension = new URL(url).pathname.split('.').at(-1).toLowerCase();
        if (mediaType[extension] && !media.canPlayType(mediaType[extension])) {
          report('warning', 'audio.unsupported-format', `${fx.id} (.${extension})`, fx.line);
          continue;
        }
        media.src = url;
        if (!sound.fx.paused && enabled) play(sound);
        return;
      }
      sound.failed = true;
      report('warning', 'audio.unavailable', fx.id, fx.line);
    }
    media.addEventListener('error', () => {
      if (sound.disposed) return;
      report('warning', 'audio.decode', `${fx.id} (${media.error?.message || media.error?.code || 'media error'})`, fx.line);
      tryNext();
    });
    media.addEventListener('loadedmetadata', () => {
      if (sound.position > 0) {
        media.currentTime = Number.isFinite(media.duration) ? Math.min(sound.position, media.duration) : sound.position;
        sound.position = 0;
      }
    });
    media.addEventListener('ended', () => { if (shots.has(sound)) stop(sound); });
    tryNext();
    return sound;
  }
  function play(sound) {
    if (sound.failed || !sound.media.getAttribute('src')) return;
    sound.media.play().catch(error => {
      if (!sound.disposed && error.name !== 'AbortError' && error.name !== 'NotSupportedError') {
        report('warning', 'audio.play', String(error), sound.fx.line);
      }
    });
  }
  function set(group, fx, position = 0, restore = false) {
    const old = channels.get(group);
    if (!fx.id) {
      stop(old, fx.seconds);
      channels.delete(group);
      return;
    }
    if (old?.fx.id === fx.id && !restore) {
      const wasPaused = old.fx.paused;
      if (!old.fadeIn && old.fx.volume !== fx.volume) gain(old, fx.volume, fx.seconds);
      old.fx = fx;
      old.media.loop = fx.loop;
      if (fx.paused) old.media.pause();
      else if (wasPaused && enabled) play(old);
    } else {
      stop(old, fx.seconds);
      channels.set(group, create(group, fx, position, restore ? 0 : fx.seconds));
    }
  }
  function stopVoice() {
    for (const sound of shots) if (sound.fx.name === 'voice') stop(sound);
  }
  function shot(fx) {
    if (fx.name !== 'voice' && fx.name !== 'playse') return;
    if (fx.name === 'voice') stopVoice();
    const sound = create(fx.name === 'voice' ? 'voice' : 'se', fx);
    if (sound.failed) stop(sound);
    else shots.add(sound);
  }
  const time = group => {
    const sound = channels.get(group);
    const media = sound?.media;
    return media && !sound.failed && media.readyState >= 1 && !media.error && !media.ended &&
      Number.isFinite(media.currentTime) ? media.currentTime : null;
  };
  return {
    unlock, set, shot, stopVoice, volume, time,
    resetClock() {
      const sound = channels.get('bgm');
      if (!sound) return;
      sound.position = 0;
      if (sound.media.readyState >= 1) sound.media.currentTime = 0;
    },
    unavailable() { return channels.get('bgm')?.failed === true; },
    stopMusic(seconds) {
      if (!seconds) for (const {cleanup} of fading.values()) cleanup();
      for (const sound of channels.values()) stop(sound, seconds);
      channels.clear();
    },
    stopShots() { for (const sound of shots) stop(sound); },
  };
}
