// Exercise the exported browser WASM and reducer, not the source checkout.
// The story and expected beats come from TestStageD26PreviewAndExport.
import assert from 'node:assert/strict';
import {readFileSync} from 'node:fs';
import {resolve} from 'node:path';
import {pathToFileURL} from 'node:url';

const base = pathToFileURL(resolve(process.argv[2], 'index.html'));
const asset = file => readFileSync(new URL(file, base));
const {createKtoryWasm} = await import(new URL('./runtime/ktory-wasm.js', base));
const {stageDeliveries} = await import(new URL('./runtime/stage-deliveries.js', base));
const {initialStage, stageTags, reduceStage} = await import(new URL('./runtime/stage-reducer.js', base));
const wasm = await createKtoryWasm(asset('runtime/ktory_wasm.wasm'), 0);
const stage = initialStage(), session = wasm.createSession();
const report = (...args) => assert.fail(JSON.stringify(args));
const normalize = stageTags(JSON.parse(asset('runtime/standard_tags.json')), report);
const beats = [], animations = [];
let step = await session.start(asset('story/main.ktr').toString(), 'en', undefined, undefined, 0);
for (let i = 0; i < 32; ++i) {
  for (const {event, tags, line, continuing, partial} of stageDeliveries(step)) {
    const dialogue = event?.payload?.stepType === 0 && event.isMain;
    const result = reduceStage(stage, tags.map(tag => normalize(tag, line)).filter(Boolean), {
      dialogue, continuing, directive: event?.payload?.stepType === 1 && event.isMain,
      speakerId: event?.payload?.speakerId, report,
    });
    animations.push(...result.animations.map(a => [a.target, a.name]));
    if (dialogue && !partial) {
      if (line !== 12) {
        assert.equal(stage.portraits.left.defaultExpression, 'phos');
        assert.equal(stage.portraits.left.expression, line <= 7 ? 'hakumei' : 'phos');
      }
      if (line === 8) {
        assert.equal(stage.portraits.right.expression, 'hakumei');
        assert.equal(result.shots[0].speaker, 'a');
      }
      beats.push([line, stage.activeSpeaker, stage.portraits.left?.id, stage.portraits.right?.id]);
    }
  }
  if (step.status === 'Completed' || beats.length === 5) break;
  const token = [step.presentationId, step.sessionId];
  if (step.timing?.phase === 'printing') step = await session.printed(...token);
  else if (step.timing?.canClick) step = await session.click(...token);
  else step = await session.tick(0.016, step.sessionId, {});
}
assert.deepEqual(beats, [
  [6, 'a', 'phos', 'hakumei'],
  [7, '', 'phos', 'hakumei'],
  [8, 'b', 'phos', 'hakumei'],
  [10, 'a', 'phos', undefined],
  [12, '', undefined, undefined],
]);
assert.deepEqual(animations, [
  ['left', 'fade'], ['right', 'slide'], ['right', 'jump'], ['left', 'instant'],
]);
console.log('D26 export verified', JSON.stringify({beats, animations}));
