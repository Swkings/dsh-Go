import type common from '@ohos.app.ability.common';
import fileUri from '@ohos.file.fileuri';
import fs from '@ohos.file.fs';
import picker from '@ohos.file.picker';
import { webFileSelection } from './WebFilePolicy';

type Current = () => boolean;

interface ImportRequest {
  kind: string;
  dir: string;
}

export interface ImportState {
  name: string;
  error: string;
}

function selection(error: string = '', name: string = ''): ImportState {
  return { name: name, error: error };
}

function suffixes(kind: string): string {
  switch (kind) {
    case 'card': return '.json,.png,.charx';
    case 'chat': return '.jsonl';
    case 'book':
    case 'script':
    case 'preset': return '.json';
    case 'pack': return '.dshpack';
    case 'plugin': return '.tgz';
    case 'backup': return '.zip';
    case 'preferences': return '.json,.xml';
    default: return '';
  }
}

export class DocumentExport {
  readonly cacheDir: string;
  readonly filesDir: string;
  private context: common.UIAbilityContext;

  constructor(context: common.UIAbilityContext) {
    this.context = context;
    this.cacheDir = context.cacheDir;
    this.filesDir = context.filesDir;
  }

  async select(value: string, current: Current): Promise<ImportState> {
    if (!current()) return selection();
    let request: ImportRequest;
    try {
      request = JSON.parse(value) as ImportRequest;
      if (Object.keys(request).length !== 2 || typeof request.dir !== 'string' ||
        !/^dsh-import-[0-9]+$/.test(request.dir) ||
        (request.kind !== 'upload' && !suffixes(request.kind))) return selection('share/dialog');
    } catch (_) {
      return selection('share/dialog');
    }
    const dir = this.cacheDir + '/' + request.dir;
    try {
      // Pin Go's private directory across the external picker. A retired
      // request can lose its directory while the system dialog is visible.
      const folder = await fs.open(dir, fs.OpenMode.READ_ONLY | fs.OpenMode.DIR | fs.OpenMode.NOFOLLOW);
      try {
        const original = await fs.stat(folder.fd);
        if (!current()) return selection();
        let chosen: string[];
        try {
          const options = new picker.DocumentSelectOptions();
          options.selectMode = picker.DocumentSelectMode.FILE;
          options.maxSelectNumber = 1;
          if (request.kind !== 'upload') options.fileSuffixFilters = [suffixes(request.kind)];
          chosen = await new picker.DocumentViewPicker(this.context).select(options);
        } catch (_) {
          return selection('share/dialog');
        }
        if (!current() || chosen.length === 0) return selection();
        const files = webFileSelection(chosen, false);
        if (files.length !== 1) return selection('share/read');
        return await this.stage(files[0], dir, original.ino, current, request.kind === 'upload');
      } finally {
        await fs.close(folder);
      }
    } catch (_) {
      return selection('share/read');
    }
  }

  private async stage(uri: string, dir: string, ino: bigint, current: Current, upload: boolean): Promise<ImportState> {
    // Match NativeFilePolicy before FileUri can normalize dot segments.
    if (/[?#]/.test(uri)) return selection('share/read');
    for (const part of uri.substring(uri.indexOf('/', 7)).split('/')) {
      const decoded = decodeURIComponent(part);
      if (decoded === '.' || decoded === '..' || /[\x00-\x1f\x7f/\\]/.test(decoded)) return selection('share/read');
    }
    const name = new fileUri.FileUri(uri).name;
    if (!name || name === '.' || name === '..' || /[\\/\x00]/.test(name)) return selection('share/read');
    const source = await fs.open(uri, fs.OpenMode.READ_ONLY | fs.OpenMode.NOFOLLOW | fs.OpenMode.NONBLOCK);
    try {
      const info = await fs.stat(source.fd);
      if (!info.isFile() || !Number.isSafeInteger(info.size) || info.size < 0) return selection('share/read');
      if (upload && info.size > 1024 * 1024 * 1024) return selection('WORKSPACE_UPLOAD_TOO_LARGE');
      if ((await fs.lstat(dir)).ino !== ino || (await fs.listFile(dir, { listNum: 1 })).length !== 0) {
        return selection('share/read');
      }
      if (!current()) return selection();
      const path = dir + '/input';
      const output = await fs.open(path, fs.OpenMode.CREATE | fs.OpenMode.WRITE_ONLY |
        fs.OpenMode.NOFOLLOW | fs.OpenMode.NONBLOCK);
      try {
        const target = await fs.stat(output.fd);
        if (!target.isFile() || target.size !== 0 || (await fs.lstat(dir)).ino !== ino) return selection('share/read');
        const staged = async (): Promise<boolean> => (await fs.lstat(path)).ino === target.ino;
        const result = await this.copy(source.fd, output.fd, info.size, current, upload ? staged : undefined);
        if (result === 'cancelled' || !current()) return selection();
        if (result !== 'saved' || (await fs.stat(source.fd)).size !== info.size ||
          (await fs.lstat(dir)).ino !== ino || (await fs.lstat(path)).ino !== target.ino) return selection('share/read');
        return selection('', name);
      } finally {
        await fs.close(output);
      }
    } finally {
      await fs.close(source);
    }
  }

  async save(name: string, current: Current): Promise<string> {
    if (!current()) return 'cancelled';
    if (name.length === 0 || name === '.' || name === '..' || /[\\/\x00]/.test(name)) return 'share/dialog';
    const dir = this.cacheDir + '/dsh-document-export';
    try {
      const folder = await fs.lstat(dir);
      if (!folder.isDirectory() || folder.isSymbolicLink()) return 'share/write';
      // Hold the staged file, not a path that could name the next export
      // if this document is retired while the picker is showing.
      const source = await fs.open(dir + '/' + name, fs.OpenMode.READ_ONLY | fs.OpenMode.NOFOLLOW | fs.OpenMode.NONBLOCK);
      try {
        const info = await fs.stat(source.fd);
        if (!info.isFile()) return 'share/write';
        if (!current()) return 'cancelled';
        let selected: string[];
        try {
          selected = await new picker.DocumentViewPicker(this.context).save({ newFileNames: [name] });
        } catch (_) {
          return 'share/dialog';
        }
        if (!current() || selected.length !== 1 || selected[0].length === 0) return 'cancelled';
        const output = await fs.open(selected[0], fs.OpenMode.READ_WRITE | fs.OpenMode.TRUNC);
        try {
          return await this.copy(source.fd, output.fd, info.size, current);
        } finally {
          await fs.close(output);
        }
      } finally {
        await fs.close(source);
      }
    } catch (_) {
      return 'share/write';
    }
  }

  private async copy(source: number, output: number, size: number, current: Current,
    staged?: () => Promise<boolean>): Promise<string> {
    const buffer = new ArrayBuffer(256 * 1024);
    let offset = 0;
    const checkInterval = 1024 * 1024;
    let nextCheck = checkInterval;
    while (offset < size) {
      // Cancelling one upload unlinks its stage but leaves ArkWeb and both fds alive.
      // Check by bytes copied, independent of short reads or writes.
      if (staged && offset >= nextCheck) {
        if (!(await staged())) return 'share/write';
        nextCheck += checkInterval;
      }
      if (!current()) return 'cancelled';
      const count = await fs.read(source, buffer, { offset: offset, length: Math.min(size - offset, buffer.byteLength) });
      if (count === 0) return 'share/write';
      let written = 0;
      while (written < count) {
        if (!current()) return 'cancelled';
        const n = await fs.write(output, buffer.slice(written, count), { offset: offset + written });
        if (n === 0) return 'share/write';
        written += n;
      }
      offset += count;
    }
    if (staged && !(await staged())) return 'share/write';
    if (!current()) return 'cancelled';
    await fs.fsync(output);
    return 'saved';
  }
}
