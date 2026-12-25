import type common from '@ohos.app.ability.common';
import fs from '@ohos.file.fs';
import picker from '@ohos.file.picker';

type Current = () => boolean;

export class DocumentExport {
  readonly cacheDir: string;
  private context: common.UIAbilityContext;

  constructor(context: common.UIAbilityContext) {
    this.context = context;
    this.cacheDir = context.cacheDir;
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

  private async copy(source: number, output: number, size: number, current: Current): Promise<string> {
    const buffer = new ArrayBuffer(256 * 1024);
    let offset = 0;
    while (offset < size) {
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
    if (!current()) return 'cancelled';
    await fs.fsync(output);
    return 'saved';
  }
}
