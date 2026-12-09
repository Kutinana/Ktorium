import assert from 'node:assert/strict';
import {test} from 'node:test';
import {finalize, makeSubmission, readySubmissions, submissions} from './macos-notary.mjs';

const record = makeSubmission({
  tag: 'v1.2.3-beta.1',
  commit: 'a'.repeat(40),
  run: '100',
  attempt: '1',
  image: '200',
  uuid: '2efe2717-52ef-43a5-96dc-0797e4ca1041',
  digest: 'b'.repeat(64),
});
const name = 'Ktorium-v1.2.3-beta.1-macos-arm64.dmg';
const signedDigest = 'c'.repeat(64);

function fixture() {
  const calls = [];
  const artifacts = new Map([
    ['200', {id: 200, name: 'macos-notary-image-100-1', workflow_run: {id: 100}}],
    ['300', {id: 300, name: 'macos-notary-submission-100-1', workflow_run: {id: 100}}],
  ]);
  const release = {draft: false, assets: []};
  const run = {
    event: 'push', path: '.github/workflows/release.yml@refs/tags/v1.2.3-beta.1',
    head_branch: record.tag, head_sha: record.commit,
  };
  return {
    calls, artifacts, release, run,
    github: {
      async *artifacts() { yield* artifacts.values(); },
      async artifact(id) { return artifacts.get(id); },
      async run() { return run; },
      async tagCommit() { return record.commit; },
      async release() { return release; },
      async remove(id) {
        calls.push(`remove ${id}`);
        artifacts.delete(id);
      },
    },
    apple: {
      async status() {
        calls.push('check Apple');
        return 'Accepted';
      },
      async log() {
        calls.push('fetch rejection log');
        return {status: 'Invalid'};
      },
    },
    publish: {
      async staple() {
        calls.push('staple and validate');
        return signedDigest;
      },
      async upload() {
        calls.push('upload to Release');
        release.assets.push({name, digest: `sha256:${signedDigest}`});
      },
      async digest() {
        calls.push('confirm Release digest');
        return release.assets.find(asset => asset.name === name)?.digest;
      },
    },
  };
}

const pendingItem = {...record, manifest: '300'};

test('an empty queue does not contact Apple', async () => {
  const f = fixture();
  f.artifacts.clear();
  const entries = await submissions(f.github, '', assert.fail);
  assert.deepEqual(await readySubmissions(f.github, f.apple, entries), []);
  assert.deepEqual(f.calls, []);
});

test('only a tag release can supply pending artifacts', async () => {
  const f = fixture();
  assert.deepEqual(await submissions(f.github, '', async () => record), [pendingItem]);
  f.run.event = 'pull_request';
  assert.deepEqual(await submissions(f.github, '', assert.fail), []);
  f.run.event = 'push';
  f.github.tagCommit = async () => 'd'.repeat(40);
  assert.deepEqual(await submissions(f.github, '', async () => record), []);
});

test('one malformed manifest does not fail recurring scans', async () => {
  const f = fixture();
  const results = await submissions(f.github, '', async () => ({...record, image: 'wrong'}));
  assert.deepEqual(results, []);
});

test('pending and temporary Apple errors do not start a publish job', async () => {
  const f = fixture();
  f.apple.status = async () => 'In Progress';
  assert.deepEqual(await readySubmissions(f.github, f.apple, [pendingItem]), []);
  f.apple.status = async () => { throw new Error('temporary timeout'); };
  assert.deepEqual(await readySubmissions(f.github, f.apple, [pendingItem]), []);
  assert.equal(f.artifacts.size, 2);
});

test('accepted waits for the original Release to be published', async () => {
  const f = fixture();
  f.release.draft = true;
  assert.deepEqual(await readySubmissions(f.github, f.apple, [pendingItem]), []);
  f.release.draft = false;
  assert.deepEqual(await readySubmissions(f.github, f.apple, [pendingItem]), [
    {...pendingItem, status: 'Accepted'},
  ]);
});

test('accepted uploads before cleanup and skips work after the artifacts are gone', async () => {
  const f = fixture();
  const entry = {...pendingItem, status: 'Accepted'};
  assert.equal(await finalize(f.github, f.apple, entry, f.publish), 'published');
  assert.equal(await finalize(f.github, f.apple, entry, f.publish), 'skipped');
  assert.deepEqual(f.calls, [
    'staple and validate', 'upload to Release', 'confirm Release digest', 'remove 200', 'remove 300',
  ]);
});

test('a retry can reuse a Release attachment with the matching digest', async () => {
  const f = fixture();
  f.release.assets.push({name, digest: `sha256:${signedDigest}`});
  assert.equal(await finalize(f.github, f.apple, {...pendingItem, status: 'Accepted'}, f.publish), 'published');
  assert.deepEqual(f.calls, ['staple and validate', 'confirm Release digest', 'remove 200', 'remove 300']);
});

test('an upload failure or mismatched Release attachment leaves the original DMG intact', async () => {
  const f = fixture();
  f.publish.upload = () => { throw new Error('upload failed'); };
  const entry = {...pendingItem, status: 'Accepted'};
  await assert.rejects(finalize(f.github, f.apple, entry, f.publish), /upload failed/);
  f.release.assets.push({name, digest: 'sha256:different'});
  assert.equal(await finalize(f.github, f.apple, entry, f.publish), 'skipped');
  assert.equal(f.artifacts.size, 2);
});

test('rejection records the log and removes the artifacts before reporting failure once', async () => {
  const f = fixture();
  f.apple.status = async () => 'Invalid';
  f.github.release = assert.fail;
  const [entry] = await readySubmissions(f.github, f.apple, [pendingItem]);
  await assert.rejects(finalize(f.github, f.apple, entry, f.publish), /Apple declined/);
  assert.equal(await finalize(f.github, f.apple, entry, f.publish), 'skipped');
  assert.deepEqual(f.calls, ['fetch rejection log', 'remove 200', 'remove 300']);
});
