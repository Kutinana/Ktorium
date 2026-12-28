const defaultWasmUrl = new URL('./ktory_wasm.wasm', import.meta.url);
const readerCatalog = './samples.json';

export class KtoryError extends Error {
  constructor(code, message, options) {
    super(message, options);
    this.name = 'KtoryError';
    this.code = code;
  }
}

function serialize(value) {
  try {
    return JSON.stringify(value, (_key, item) => {
      if (typeof item === 'number' && !Number.isFinite(item)) {
        throw new TypeError('Expected a finite number.');
      }
      return item;
    });
  } catch (cause) {
    throw new KtoryError('INVALID_ARGUMENT', cause.message, { cause });
  }
}

async function fetchAsset(url) {
  const response = await fetch(url);
  if (!response.ok) throw new Error(`Could not load ${url} (HTTP ${response.status})`);
  return response;
}

function declarationJson(declarations) {
  return typeof declarations === 'string' ? declarations : serialize(declarations ?? null);
}

function optionalClock(deltaTime, sourcePositions) {
  return deltaTime === undefined ? [] : [deltaTime, sourcePositions];
}

// Retained slots can be recycled out of order. Copy only the path to a
// changed slot so previously returned states still describe their own turn.
function changeSlot(node, slot, level, value) {
  const next = node ? node.slice() : [];
  const index = Math.floor(slot / (16 ** level)) % 16;
  next[index] = level ? changeSlot(next[index], slot, level - 1, value) : value;
  return next.some(Boolean) ? next : null;
}

function collectSlots(node, level, items) {
  if (node) for (const value of node) {
    if (!value) continue;
    if (level) collectSlots(value, level - 1, items);
    else items.push(value);
  }
  return items;
}

function lazyValue(object, key, read) {
  const set = value => Object.defineProperty(object, key,
    { value, writable: true, configurable: true, enumerable: true });
  Object.defineProperty(object, key, { configurable: true, enumerable: true,
    get() { const value = read(); set(value); return value; }, set });
}

const emptyFrozenArray = Object.freeze([]);

function deepFreeze(value) {
  if (!value || typeof value !== 'object' || Object.isFrozen(value)) return value;
  Object.freeze(value);
  if (Array.isArray(value)) {
    for (let i = 0; i < value.length; i++) deepFreeze(value[i]);
  } else {
    for (const key of Object.keys(value)) deepFreeze(value[key]);
  }
  return value;
}

function copyValue(value) {
  return typeof structuredClone === 'function' ? structuredClone(value) : JSON.parse(JSON.stringify(value));
}

function readTiming(timing) {
  return timing && { ...timing, fastForwardLockRemaining: timing.fastForwardLockRemaining ?? Infinity };
}

function readLaneTimings(lanes, timing, state, freeze = false) {
  const result = lanes.map(lane => {
    const laneTiming = lane.isMain && lane.token.sessionId === state.sessionId &&
      lane.token.presentationId === state.presentationId ? readTiming(timing) : null;
    const next = { ...lane, timing: freeze && laneTiming ? Object.freeze(laneTiming) : laneTiming };
    return freeze ? Object.freeze(next) : next;
  });
  return freeze ? Object.freeze(result) : result;
}

export class SessionChanges {
  revision = 0;
  constructor(options = {}) {
    this.frozenViews = Boolean(options?.frozenViews);
  }
  apply(reply) {
    const change = reply.changes;
    if (!change) {
      if ('timing' in reply) {
        reply.timing = readTiming(reply.timing);
        reply.activePresentations = readLaneTimings(reply.activePresentations, reply.timing, reply);
        reply.retainedPresentations = readLaneTimings(reply.retainedPresentations, reply.timing, reply);
      }
      return reply;
    }
    const frozen = this.frozenViews;
    if (change.reset) {
      this.fields = {};
      this.main = null;
      this.visited = [];
      this.recent = {};
      this.slots = null;
      this.level = 0;
    } else if (change.revision !== this.revision + 1) {
      throw new KtoryError('SESSION', 'Out-of-order session reply.');
    }
    if (frozen) {
      for (const value of Object.values(change.fields)) deepFreeze(value);
    }
    const fields = this.fields = { ...this.fields, ...change.fields };
    if (change.reset || 'main' in change.fields || 'payload' in change.fields || 'choice' in change.fields) {
      const nextMain = fields.main ? { ...fields.main, payload: fields.payload, choice: fields.choice } : null;
      this.main = nextMain && frozen ? Object.freeze(nextMain) : nextMain;
    }
    const main = this.main;
    for (const [slot, value] of change.slots) {
      while (slot >= 16 ** (this.level + 1)) {
        this.slots = [this.slots];
        this.level++;
      }
      const entry = value === true ? main : (frozen ? deepFreeze(value) : value);
      this.slots = changeSlot(this.slots, slot, this.level, entry);
    }
    this.revision = change.revision;
    const state = { outputEvents: reply.outputEvents, deliveryEvents: reply.deliveryEvents,
      clockResetRequests: reply.clockResetRequests,
      snapshot: reply.snapshot, scriptChanged: reply.scriptChanged };
    const hasTiming = 'timing' in reply;
    if (hasTiming) {
      state.timing = readTiming(reply.timing);
      state.presentationEvents = reply.presentationEvents;
      state.hasPendingDisplayLifetime = reply.hasPendingDisplayLifetime;
    }
    function copyLanes(lanes) {
      if (!frozen) {
        const copies = copyValue(lanes);
        return hasTiming ? readLaneTimings(copies, reply.timing, fields, false) : copies;
      }
      return hasTiming ? readLaneTimings(lanes, reply.timing, fields, true) : Object.freeze(lanes);
    }
    for (const [key, value] of Object.entries(fields)) {
      if (key === 'main') continue;
      if (!frozen && value && typeof value === 'object') lazyValue(state, key, () => copyValue(value));
      else state[key] = value;
    }
    const visited = this.visited;
    for (const id of change.visitedAdded) visited.push(id);
    const length = visited.length;
    lazyValue(state, 'visitedItems', () => {
      const copy = visited.slice(0, length);
      return frozen ? Object.freeze(copy) : copy;
    });
    lazyValue(state, 'activePresentations', () => main ? copyLanes([main]) : (frozen ? emptyFrozenArray : []));
    const slots = this.slots, level = this.level;
    lazyValue(state, 'retainedPresentations', () => {
      const values = collectSlots(slots, level, []);
      if (fields.status === 'AwaitingChoice' && main) values.push(main);
      return values.length ? copyLanes(values) : (frozen ? emptyFrozenArray : []);
    });
    for (const key of ['recentTags', 'recentLaneTags', 'diagnostics']) {
      let items = this.recent[key];
      if (!items) {
        items = frozen ? emptyFrozenArray : [];
        this.recent[key] = items;
      }
      if (reply[key].length) {
        const added = frozen ? reply[key].map(deepFreeze) : reply[key];
        items = items.concat(added).slice(-50);
        if (frozen) Object.freeze(items);
        this.recent[key] = items;
      }
      if (!frozen) lazyValue(state, key, () => copyValue(items));
      else state[key] = items;
    }
    return state;
  }
}

export async function createKtoryWasm(source = defaultWasmUrl, defaultConditionMode = 1) {
  let wasm;
  try {
    const bytes = typeof source === 'string' || source instanceof URL
      ? await (await fetchAsset(source)).arrayBuffer()
      : source;
    const { instance } = await WebAssembly.instantiate(bytes);
    wasm = instance.exports;
    if (!(wasm.memory instanceof WebAssembly.Memory) || [
      'alloc', 'dealloc', 'lint', 'lint_with_declarations',
      'session_create', 'session_dispose', 'session_invoke',
    ].some(name => typeof wasm[name] !== 'function')) {
      throw new Error('Expected the Ktory WebAssembly module.');
    }
  } catch (cause) {
    throw new KtoryError('WASM_LOAD', cause.message, { cause });
  }
  const encoder = new TextEncoder();
  const decoder = new TextDecoder();
  const lintSessions = ['lint_session_create', 'lint_session_dispose', 'lint_session_reset',
    'lint_session_edit_line'].every(name => typeof wasm[name] === 'function');
  const snapshots = (wasm.session_has_snapshots?.() ?? 1) !== 0;

  function invoke(name, strings, prefix = []) {
    const buffers = [];
    try {
      for (const string of strings) {
        if (typeof string !== 'string') throw new KtoryError('INVALID_ARGUMENT', 'Expected a string.');
        const bytes = encoder.encode(string);
        const ptr = wasm.alloc(bytes.length) >>> 0;
        buffers.push([ptr, bytes.length]);
        new Uint8Array(wasm.memory.buffer, ptr, bytes.length).set(bytes);
      }

      // The ABI packs the pointer into the low 32 bits and the length into the high 32 bits.
      const packed = wasm[name](...prefix, ...buffers.flat());
      const ptr = Number(packed & 0xFFFFFFFFn);
      const length = Number(BigInt.asUintN(64, packed) >> 32n);
      try {
        const json = JSON.parse(decoder.decode(new Uint8Array(wasm.memory.buffer, ptr, length)));
        if (typeof json?.error === 'string') {
          const code = name.startsWith('session_') ? 'SESSION' : 'INVALID_ARGUMENT';
          throw new KtoryError(code, json.error);
        }
        return json;
      } finally {
        wasm.dealloc(ptr, length);
      }
    } catch (cause) {
      if (cause instanceof KtoryError) throw cause;
      throw new KtoryError('WASM_RUNTIME', cause.message, { cause });
    } finally {
      for (const [ptr, length] of buffers) wasm.dealloc(ptr, length);
    }
  }

  const runtime = {
    ...(typeof wasm.inspect_project === 'function' ? {
      inspectProject(files, currentPath) {
        const sources = files instanceof Map ? Object.fromEntries(files) : files;
        return invoke('inspect_project', [serialize(sources), currentPath]);
      },
    } : {}),
    lint(script) {
      return invoke('lint', [script]);
    },
    lintWithDeclarations(script, declarations) {
      return invoke('lint_with_declarations', [script, declarationJson(declarations)]);
    },
    ...(typeof wasm.lint_with_project_declarations === 'function' ? {
      lintWithProjectDeclarations(script, declarations) {
        return invoke('lint_with_project_declarations', [script, declarationJson(declarations)]);
      },
    } : {}),
    ...(typeof wasm.inspect_declarations === 'function' ? {
      inspectDeclarations(declarations = null) {
        return invoke('inspect_declarations', [declarationJson(declarations)]);
      },
    } : {}),
    ...(lintSessions ? {
      createLintSession() {
        let handle = wasm.lint_session_create() >>> 0;
        if (!handle) throw new KtoryError('SESSION', 'Lint session limit reached.');
        function requireHandle() {
          if (!handle) throw new KtoryError('DISPOSED', 'No active lint session.');
        }
        return {
          reset(script, files = null) {
            requireHandle();
            return invoke('lint_session_reset', [script, declarationJson(files)], [handle]);
          },
          editLine(line, text) {
            requireHandle();
            if (!Number.isInteger(line) || line < 0 || line > 0xFFFFFFFF) {
              throw new KtoryError('INVALID_ARGUMENT', 'Expected a zero-based line index.');
            }
            return invoke('lint_session_edit_line', [text], [handle, line]);
          },
          dispose() {
            if (handle) wasm.lint_session_dispose(handle);
            handle = 0;
          },
        };
      },
    } : {}),
    createSession(onStateChanges, options) {
      if (typeof onStateChanges === 'object' && onStateChanges !== null) {
        options = onStateChanges;
        onStateChanges = undefined;
      }
      let handle = wasm.session_create() >>> 0;
      const changes = typeof wasm.session_start_source === 'function' ? new SessionChanges(options) : null;
      function readReply(reply) {
        const state = changes ? changes.apply(reply) : reply;
        if (reply.changes && onStateChanges) onStateChanges(reply);
        return state;
      }

      if (!handle) throw new KtoryError('SESSION', 'Session limit reached.');

      function requireHandle() {
        if (!handle) throw new KtoryError('DISPOSED', 'No active session.');
      }

      function call(method, args = []) {
        requireHandle();
        const request = changes ? { method, args, cursor: changes.revision } : { method, args };
        const reply = invoke('session_invoke', [serialize(request)], [handle]);
        return readReply(reply);
      }

      return {
        ...(typeof wasm.session_start_project === 'function' ? {
          async startProject(files, entryPath = null, requestedLocale = null, entryBlock = null,
            secondaryLocale = null, conditionMode = defaultConditionMode) {
            requireHandle();
            if (![0, 1, 2].includes(conditionMode)) {
              throw new KtoryError('INVALID_ARGUMENT', 'Expected condition mode 0, 1 or 2.');
            }
            const sources = files instanceof Map ? Object.fromEntries(files) : files;
            const options = [requestedLocale, entryBlock, secondaryLocale, conditionMode];
            return readReply(invoke('session_start_project', [serialize({
              files: sources, entryPath, options,
            })], [handle]));
          },
        } : {}),
        async start(script, requestedLocale = null, entryBlock = null, secondaryLocale = null, conditionMode = defaultConditionMode) {
          if (![0, 1, 2].includes(conditionMode)) {
            throw new KtoryError('INVALID_ARGUMENT', 'Expected condition mode 0, 1 or 2.');
          }
          if (changes && typeof script === 'string') {
            requireHandle();
            const options = serialize([requestedLocale, entryBlock || null, secondaryLocale, conditionMode]);
            return readReply(invoke('session_start_source', [script, options], [handle]));
          }
          return call('start', [script, requestedLocale, entryBlock || null, secondaryLocale, conditionMode]);
        },
        async step(expectedPresentationId = null, expectedSessionId = null, deltaTime, sourcePositions = {}) {
          return call('step', [expectedPresentationId, expectedSessionId, ...optionalClock(deltaTime, sourcePositions)]);
        },
        async choice(choiceId, expectedPresentationId = null, expectedSessionId = null, deltaTime, sourcePositions = {}) {
          return call('choice', [choiceId, expectedPresentationId, expectedSessionId, ...optionalClock(deltaTime, sourcePositions)]);
        },
        async break(expectedPresentationId = null, expectedSessionId = null, deltaTime, sourcePositions = {}) {
          return call('break', [expectedPresentationId, expectedSessionId, ...optionalClock(deltaTime, sourcePositions)]);
        },
        async printed(presentationId, sessionId) {
          return call('printed', [presentationId, sessionId]);
        },
        async click(presentationId, sessionId) {
          return call('click', [presentationId, sessionId]);
        },
        async requestAdvance(presentationId, sessionId) {
          return call('requestAdvance', [presentationId, sessionId]);
        },
        async tick(deltaSeconds, sessionId, sourcePositions) {
          return call('tick', sourcePositions === undefined
            ? [deltaSeconds, sessionId] : [deltaSeconds, sessionId, sourcePositions]);
        },
        async setLanguage(locale, expectedPresentationId = null, expectedSessionId = null) {
          return call('setLanguage', [locale, expectedPresentationId, expectedSessionId]);
        },
        async setSecondaryLanguage(locale, expectedPresentationId = null, expectedSessionId = null) {
          return call('setSecondaryLanguage', [locale, expectedPresentationId, expectedSessionId]);
        },
        async reportClockPosition(sourceName, position, sessionId, deltaTime, sourcePositions = {}) {
          return call('reportClockPosition', [sourceName, position, sessionId, ...optionalClock(deltaTime, sourcePositions)]);
        },
        async advanceClocks(deltaTime, sessionId, sourcePositions) {
          return call('advanceClocks', sourcePositions === undefined
            ? [deltaTime, sessionId] : [deltaTime, sessionId, sourcePositions]);
        },
        ...(snapshots ? {
          async exportSnapshot() { return call('exportSnapshot'); },
          async restoreSnapshot(snapshot) { return call('restoreSnapshot', [snapshot]); },
        } : {}),
        ...(changes ? {
          async releaseOutput(presentationId, sessionId) { return call('releaseOutput', [presentationId, sessionId]); },
          async observe() { return call('observe'); },
        } : {}),
        ...(changes && typeof wasm.session_refresh_source === 'function' ? {
          async refreshDialogue(script) {
            requireHandle();
            const reply = invoke('session_refresh_source', [script], [handle, changes.revision]);
            return reply && readReply(reply);
          },
        } : {}),
        async provideEvaluations(expectedSessionId, answers = null) {
          return call('provideEvaluations', [expectedSessionId, answers]);
        },
        async lint(script) {
          requireHandle();
          return runtime.lint(script);
        },
        dispose() {
          if (handle) wasm.session_dispose(handle);
          handle = 0;
        }
      };
    }
  };
  return runtime;
}

export async function createReaderWasm(source, samplesUrl = new URL(readerCatalog, import.meta.url)) {
  const [runtime, { samples, declarations }] = await Promise.all([
    createKtoryWasm(source),
    fetchAsset(samplesUrl).then(response => response.json())
  ]);
  return {
    ...runtime.createSession({ frozenViews: true }),
    async getSamples() {
      return { ...samples };
    },
    async lintSample(script) {
      return runtime.lintWithDeclarations(script, declarations).scriptDiagnostics;
    }
  };
}
