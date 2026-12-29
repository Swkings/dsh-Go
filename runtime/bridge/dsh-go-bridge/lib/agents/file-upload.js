// Files the App hands a live session. An agent reads files by path, so they
// are written into the session's own folder, under .dsh-go/uploads, which is
// kept out of git. A channel frame is capped, so a large file arrives in
// chunks: each but the last says `more`, and only the last publishes it.
import { randomUUID } from 'node:crypto';
import { appendFileSync, existsSync, lstatSync, mkdirSync, renameSync, rmSync, writeFileSync } from 'node:fs';
import { basename, extname, join } from 'node:path';
import { AgentError } from './errors.js';

/** The App's name is a file name, never a path: its last segment, without control characters. */
function fileName(name) {
  const leaf = name.split(/[\\/]/).pop().replace(/[\x00-\x1f\x7f]/g, '').trim();
  if (!leaf || leaf === '.' || leaf === '..' || leaf.length > 200) throw new AgentError('bad-request', 'name is not a file name');
  return leaf;
}

export class FileUploads {
  #root;
  #dir;
  #unfinished = new Map(); // upload id -> { id, name, file, ended? }

  constructor(cwd) {
    this.#root = join(cwd, '.dsh-go');
    this.#dir = join(this.#root, 'uploads');
  }

  /** One chunk of base64 `data`. With `more` the reply names the upload to go on with; without, the file's path. */
  put({ name, data, upload, more, owner, discard }) {
    let part = this.#unfinished.get(upload);
    if (upload !== undefined && (!part || part.ended || part.owner !== owner)) throw new AgentError('not-found', 'this upload is not in progress');
    if (owner) this.#checkPath(part);
    if (discard) {
      if (!owner || !part) throw new AgentError('bad-request', 'an owned upload is required');
      this.#remove(part);
      return { discarded: true };
    }
    if (!part) {
      const id = randomUUID();
      part = { id, name: fileName(name), file: join(this.#dir, `.${id}.part`), owner };
      mkdirSync(this.#dir, { recursive: true });
      const ignore = join(this.#root, '.gitignore');
      if (!existsSync(ignore)) writeFileSync(ignore, '*\n', { flag: 'wx' });
      this.#unfinished.set(id, part);
      if (owner) {
        part.cancel = () => {
          try { this.#remove(part); } catch { /* Still owned for the hub's cleanup pass. */ }
        };
        owner.addEventListener('abort', part.cancel, { once: true });
      }
    }
    appendFileSync(part.file, Buffer.from(data, 'base64'), { mode: 0o600 });
    if (more) return { upload: part.id };
    // The final bytes are appended: retain cleanup ownership if publication
    // fails, but never let another chunk append them again.
    part.ended = true;
    const path = this.#free(part.name);
    renameSync(part.file, path);
    owner?.removeEventListener('abort', part.cancel);
    this.#unfinished.delete(part.id);
    return { path };
  }

  /** `name`, or `stem-2.ext`, `stem-3.ext`… when it is taken. */
  #free(name) {
    const ext = extname(name), stem = basename(name, ext);
    for (let n = 1; ; n++) {
      const path = join(this.#dir, n === 1 ? name : `${stem}-${n}${ext}`);
      if (!existsSync(path)) return path;
    }
  }

  #checkPath(part) {
    for (const path of [this.#root, this.#dir, part?.file]) {
      if (path && lstatSync(path, { throwIfNoEntry: false })?.isSymbolicLink()) {
        throw new AgentError('bad-request', 'the upload directory must be local to the session');
      }
    }
  }

  #remove(part) {
    if (part.owner) this.#checkPath(part);
    part.ended = true;
    rmSync(part.file, { force: true });
    part.owner?.removeEventListener('abort', part.cancel);
    this.#unfinished.delete(part.id);
  }

  dispose() {
    const failures = [];
    for (const [id, part] of this.#unfinished) {
      try {
        this.#remove(part);
      } catch (error) {
        // A locked part stays owned until the hub's shutdown pass.
        failures.push({ id, error });
      }
    }
    return failures;
  }
}
