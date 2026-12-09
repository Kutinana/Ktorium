import {createHash, createPrivateKey, sign} from 'node:crypto';
import {execFileSync} from 'node:child_process';
import {closeSync, openSync} from 'node:fs';
import {appendFile, mkdtemp, readFile, rm, writeFile} from 'node:fs/promises';
import {tmpdir} from 'node:os';
import {join} from 'node:path';
import {setTimeout as delay} from 'node:timers/promises';
import {pathToFileURL} from 'node:url';

const TAG = /^v(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)(-[\dA-Za-z-]+(\.[\dA-Za-z-]+)*)?(\+[\dA-Za-z-]+(\.[\dA-Za-z-]+)*)?$/;
const UUID = /^[a-f\d]{8}(?:-[a-f\d]{4}){3}-[a-f\d]{12}$/i;
const SHA256 = /^[a-f\d]{64}$/;
const ID = /^[1-9]\d*$/;
const MANIFEST = /^macos-notary-submission-([1-9]\d*)-([1-9]\d*)$/;
const dmgName = tag => `Ktorium-${tag}-macos-arm64.dmg`;
const sha256 = bytes => createHash('sha256').update(bytes).digest('hex');

export function makeSubmission({tag, commit, run, attempt, image, uuid, digest}) {
  if (typeof tag !== 'string' || !TAG.test(tag) || !/^[a-f\d]{40}$/.test(commit) ||
      ![run, attempt, image].every(id => typeof id === 'string' && ID.test(id)) ||
      typeof uuid !== 'string' || !UUID.test(uuid) || typeof digest !== 'string' || !SHA256.test(digest)) {
    throw new Error('Invalid macOS notarization record.');
  }
  return {tag, commit, run, attempt, image, uuid, digest};
}

class TemporaryGitHubError extends Error {}

function githubClient(env) {
  const base = `${env.GITHUB_API_URL}/repos/${env.GITHUB_REPOSITORY}`;
  async function request(path, method = 'GET') {
    const headers = {Accept: 'application/vnd.github+json'};
    if (env.GH_TOKEN) headers.Authorization = `Bearer ${env.GH_TOKEN}`;
    const reply = await fetch(base + path, {method, headers, signal: AbortSignal.timeout(60_000)})
      .catch(error => { throw new TemporaryGitHubError(`GitHub ${method} request failed: ${error.message}`); });
    if (reply.status === 404 || reply.status === 410) return null;
    const message = `GitHub ${method} ${path} returned HTTP ${reply.status}.`;
    if (reply.status === 429 || reply.status >= 500 ||
        (reply.status === 403 && (reply.headers.get('retry-after') || reply.headers.get('x-ratelimit-remaining') === '0'))) {
      throw new TemporaryGitHubError(message);
    }
    if (!reply.ok) throw new Error(message);
    return reply;
  }
  const json = async path => (await request(path))?.json();
  return {
    async *artifacts(run) {
      const endpoint = run ? `/actions/runs/${run}/artifacts` : '/actions/artifacts';
      for (let page = 1; ; page++) {
        const data = await json(`${endpoint}?per_page=100&page=${page}`);
        yield* data?.artifacts ?? [];
        if ((data?.artifacts.length ?? 0) < 100) return;
      }
    },
    artifact: id => json(`/actions/artifacts/${id}`),
    run: id => json(`/actions/runs/${id}`),
    async download(id) {
      return (await request(`/actions/artifacts/${id}/zip`))?.arrayBuffer();
    },
    remove: id => request(`/actions/artifacts/${id}`, 'DELETE'),
    release: tag => json(`/releases/tags/${encodeURIComponent(tag)}`),
    async tagCommit(tag) {
      let object = (await json(`/git/ref/tags/${encodeURIComponent(tag)}`))?.object;
      while (object?.type === 'tag') object = (await json(`/git/tags/${object.sha}`))?.object;
      return object?.type === 'commit' ? object.sha : null;
    },
  };
}

function appleClient(env) {
  let token, expires = 0;
  function authorization() {
    const now = Math.floor(Date.now() / 1000);
    if (now < expires - 30) return `Bearer ${token}`;
    if (!env.NOTARY_KEY || !env.NOTARY_KEY_ID || !env.NOTARY_ISSUER_ID) {
      throw new Error('Configure the App Store Connect Team API key for notarization.');
    }
    expires = now + 300;
    const encode = value => Buffer.from(JSON.stringify(value)).toString('base64url');
    const header = encode({alg: 'ES256', kid: env.NOTARY_KEY_ID, typ: 'JWT'});
    const claims = encode({iss: env.NOTARY_ISSUER_ID, iat: now, exp: expires, aud: 'appstoreconnect-v1'});
    const payload = `${header}.${claims}`;
    const key = createPrivateKey(Buffer.from(env.NOTARY_KEY, 'base64'));
    token = `${payload}.${sign('sha256', Buffer.from(payload), {key, dsaEncoding: 'ieee-p1363'}).toString('base64url')}`;
    return `Bearer ${token}`;
  }
  async function get(path) {
    const reply = await fetch(`https://appstoreconnect.apple.com/notary/v2/submissions/${path}`, {
      headers: {Authorization: authorization()},
      signal: AbortSignal.timeout(30_000),
    });
    if (!reply.ok) throw new Error(`Apple notary service returned HTTP ${reply.status}.`);
    return reply.json();
  }
  return {
    async status(uuid) { return (await get(uuid)).data.attributes.status; },
    async log(uuid) {
      const url = (await get(`${uuid}/logs`)).data.attributes.developerLogUrl;
      const reply = await fetch(url, {signal: AbortSignal.timeout(30_000)});
      if (!reply.ok) throw new Error(`Apple notary log returned HTTP ${reply.status}.`);
      return reply.json();
    },
  };
}

async function withTempDir(action) {
  const dir = await mkdtemp(join(tmpdir(), 'ktorium-notary-'));
  try {
    return await action(dir);
  } finally {
    await rm(dir, {recursive: true, force: true});
  }
}

async function unzipArtifact(github, id, name, dir) {
  const bytes = await github.download(id);
  if (!bytes) return null;
  const zip = join(dir, 'artifact.zip');
  const file = join(dir, name);
  await writeFile(zip, Buffer.from(bytes));
  // Only extract the expected file, without trusting paths in the archive.
  const fd = openSync(file, 'w');
  try {
    execFileSync('unzip', ['-p', zip, name], {stdio: ['ignore', fd, 'pipe']});
    return file;
  } finally {
    closeSync(fd);
  }
}

function releaseRun(run) {
  return run?.event === 'push' && TAG.test(run.head_branch ?? '') &&
    run.path?.split('@')[0] === '.github/workflows/release.yml';
}

async function validTagRun(github, item, run) {
  run ??= await github.run(item.run);
  return releaseRun(run) && run.head_branch === item.tag && run.head_sha === item.commit &&
    await github.tagCommit(item.tag) === item.commit;
}

function validArtifact(artifact, item, kind) {
  const name = `macos-notary-${kind}-${item.run}-${item.attempt}`;
  return artifact?.name === name && !artifact.expired && String(artifact.workflow_run?.id) === item.run;
}

export async function submissions(github, run, readManifest) {
  const pending = [];
  for await (const artifact of github.artifacts(run)) {
    const match = MANIFEST.exec(artifact.name);
    if (artifact.expired || !match || !ID.test(String(artifact.id))) continue;
    const [, runId, attempt] = match;
    try {
      const manifest = artifact.workflow_run ? artifact : await github.artifact(artifact.id);
      if (!validArtifact(manifest, {run: runId, attempt}, 'submission')) continue;
      const source = await github.run(runId);
      if (!releaseRun(source)) continue;

      const data = await readManifest(github, artifact.id);
      if (!data) continue;
      const item = makeSubmission(data);
      if (item.run !== runId || item.attempt !== attempt || !await validTagRun(github, item, source)) {
        throw new Error('the release tag or source run does not match');
      }
      if (!validArtifact(await github.artifact(item.image), item, 'image')) continue;
      pending.push({...item, manifest: String(artifact.id)});
    } catch (error) {
      console.warn(`Could not read notarization manifest ${artifact.id}: ${error.message}`);
    }
  }
  return pending;
}

export async function readySubmissions(github, apple, pending) {
  const ready = [];
  for (const item of pending) {
    try {
      const status = await apple.status(item.uuid);
      if (status === 'Invalid' || status === 'Rejected') {
        ready.push({...item, status});
      } else if (status === 'Accepted') {
        const release = await github.release(item.tag);
        if (release && !release.draft) ready.push({...item, status});
      }
    } catch (error) {
      // Keep the artifact intact if this poll cannot get a reliable answer.
      console.warn(`Will retry ${item.tag}: ${error.message}`);
    }
  }
  return ready;
}

export async function finalize(github, apple, item, {staple, upload, digest}) {
  const manifest = await github.artifact(item.manifest);
  const image = await github.artifact(item.image);
  if (!validArtifact(manifest, item, 'submission') || !validArtifact(image, item, 'image')) {
    // Another run may already have handled this submission.
    return 'skipped';
  }
  if (!await validTagRun(github, item)) throw new Error(`Release tag no longer matches ${item.tag}.`);

  const removePending = async () => {
    await github.remove(item.image);
    await github.remove(item.manifest);
  };
  if (item.status === 'Invalid' || item.status === 'Rejected') {
    try {
      console.log(JSON.stringify(await apple.log(item.uuid), null, 2));
    } catch (error) {
      console.warn(`Keeping the rejected DMG until its notarization log is available: ${error.message}`);
      return 'skipped';
    }
    await removePending();
    throw new Error(`Apple declined notarization for ${item.tag} (${item.uuid}).`);
  }
  if (item.status !== 'Accepted') return 'skipped';

  const release = await github.release(item.tag);
  if (!release || release.draft) return 'skipped';
  const finalDigest = await staple(item);
  if (!finalDigest) return 'skipped';
  const asset = release.assets.find(asset => asset.name === dmgName(item.tag));
  if (!asset) await upload(item.tag);
  const actual = await digest(item.tag, dmgName(item.tag));
  if (actual !== `sha256:${finalDigest}`) {
    console.warn(`Keeping the original DMG for ${item.tag}: the Release attachment could not be verified.`);
    return 'skipped';
  }
  await removePending();
  return 'published';
}

async function main([command, input], env) {
  if (command === 'record') {
    const {id: uuid} = JSON.parse(await readFile(input, 'utf8'));
    const tag = env.TAG;
    const record = makeSubmission({
      tag, commit: env.RELEASE_COMMIT, run: env.GITHUB_RUN_ID, attempt: env.GITHUB_RUN_ATTEMPT,
      image: env.DMG_ARTIFACT_ID, uuid, digest: sha256(await readFile(join('dist/release', dmgName(tag)))),
    });
    await writeFile('submission.json', JSON.stringify(record) + '\n');
    console.log(`Apple notarization submission for ${tag}: ${record.uuid}`);
    return;
  }

  const github = githubClient(env);
  const apple = appleClient(env);
  if (command === 'scan') {
    const run = env.SOURCE_RUN_ID || '';
    if (run && !ID.test(run)) throw new Error('Invalid release run ID.');
    const pending = await submissions(github, run, (client, id) => withTempDir(async dir => {
      const file = await unzipArtifact(client, id, 'submission.json', dir);
      return file ? JSON.parse(await readFile(file, 'utf8')) : null;
    })).catch(error => {
      if (!(error instanceof TemporaryGitHubError)) throw error;
      console.warn(`Will retry the notarization scan: ${error.message}`);
      return [];
    });
    const deadline = Date.now() + (run ? 15 * 60_000 : 0);
    let ready = await readySubmissions(github, apple, pending);
    while (pending.length && !ready.length && Date.now() + 30_000 <= deadline) {
      await delay(30_000);
      ready = await readySubmissions(github, apple, pending);
    }
    console.log(`${pending.length} pending macOS submissions, ${ready.length} ready to finish.`);
    await appendFile(env.GITHUB_OUTPUT, `entries=${JSON.stringify(ready)}\n`);
  } else if (command === 'finish') {
    const entry = JSON.parse(env.NOTARY_ENTRY);
    const item = {...makeSubmission(entry), manifest: entry.manifest, status: entry.status};
    if (typeof item.manifest !== 'string' || !ID.test(item.manifest)) throw new Error('Invalid manifest artifact ID.');
    await withTempDir(async dir => {
      const name = dmgName(item.tag);
      const result = await finalize(github, apple, item, {
        async staple() {
          const file = await unzipArtifact(github, item.image, name, dir);
          if (!file) return null;
          if (sha256(await readFile(file)) !== item.digest) throw new Error('Signed DMG checksum mismatch.');
          execFileSync('xcrun', ['stapler', 'staple', file], {stdio: 'inherit'});
          execFileSync('xcrun', ['stapler', 'validate', file], {stdio: 'inherit'});
          execFileSync('hdiutil', ['verify', '-quiet', file], {stdio: 'inherit'});
          return sha256(await readFile(file));
        },
        upload(tag) {
          execFileSync('gh', ['release', 'upload', tag, join(dir, name), '--repo', env.GITHUB_REPOSITORY], {stdio: 'inherit'});
        },
        async digest(tag, filename) {
          const assets = (await github.release(tag))?.assets ?? [];
          return assets.find(asset => asset.name === filename && asset.state === 'uploaded')?.digest;
        },
      });
      if (result === 'published') console.log(`Published ${name} and removed the pending artifacts.`);
    });
  } else {
    throw new Error('Expected record, scan, or finish.');
  }
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  await main(process.argv.slice(2), process.env);
}
