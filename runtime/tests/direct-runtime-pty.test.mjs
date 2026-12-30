import test from 'node:test';
import assert from 'node:assert/strict';
import { mkdtemp, mkdir, writeFile, rm } from 'node:fs/promises';
import { join, resolve } from 'node:path';
import { tmpdir } from 'node:os';
import { pathToFileURL } from 'node:url';
import { createPaths } from '../direct/paths.mjs';
import { createCommands } from '../direct/processes.mjs';

assert.ok(process.env.DSH_PREFIX, 'DSH_PREFIX must name the complete runtime prefix');
const prefix = resolve(process.env.DSH_PREFIX);
const load = (name) => import(pathToFileURL(join(prefix, 'node_modules/@deepseek-ai', name, 'lib/index.js')));
const { Context } = await load('cordis');
const { LocalSubprocessRuntime } = await load('dsh-subprocess-local');
const key = Symbol.for('dsh.go.direct');

for (const direct of [false, true]) for (const exit of [0, 23]) test(`native PTY preserves argv and cwd with Direct=${direct}, exit=${exit}`, async (t) => {
  const root = await mkdtemp(join(tmpdir(), 'direct-native-pty-'));
  const rootfs = join(root, 'rootfs');
  const cwd = join(rootfs, 'work');
  const bin = join(rootfs, 'direct/bin');
  const executable = join(rootfs, 'usr/bin/direct-pty-fixture');
  await Promise.all([mkdir(cwd, { recursive: true }), mkdir(bin, { recursive: true }), mkdir(join(rootfs, 'usr/bin'), { recursive: true })]);
  // This native exec wrapper is the explicit guest boundary; no PRoot or Android claim.
  await writeFile(join(bin, 'guest'), '#!/bin/sh\nexec "$@"\n', { mode: 0o755 });
  await writeFile(executable, '#!/bin/sh\nprintf "cwd=%s\\narg=%s\\nvalue=%s\\n" "$PWD" "$1" "$DIRECT_PTY_VALUE"\nexit "$2"\n', { mode: 0o755 });
  const ctx = new Context();
  const previous = globalThis[key];
  let handle;
  t.after(async () => {
    try {
      if (handle) await handle.terminate();
      await ctx.fiber.dispose();
    } finally {
      if (previous === undefined) delete globalThis[key];
      else globalThis[key] = previous;
      await rm(root, { recursive: true, force: true });
    }
  });
  const targets = [];
  if (direct) {
    const paths = createPaths(rootfs);
    const commands = createCommands({ rootfs, bin, node: process.execPath, hostShell: '/bin/sh' }, paths);
    globalThis[key] = { ...paths, ...commands, command(file, args, options) {
      // A Linux user scope owns the mapped target. Its launcher must stay native.
      targets.push([file, options.cwd, args, options.env.DIRECT_PTY_VALUE]);
      return commands.command(file, args, options);
    } };
  } else delete globalThis[key];
  await ctx.plugin(LocalSubprocessRuntime);
  const literal = 'keep /root $HOME ; single\' double" text';
  handle = await ctx.subprocess.spawnTerminal({
    argv: [direct ? '/usr/bin/direct-pty-fixture' : executable, literal, String(exit)],
    cwd: direct ? '/work' : cwd,
    env: { PATH: '/usr/bin:/bin', DIRECT_PTY_VALUE: 'kept' },
    cols: 120, rows: 24, terminalType: 'xterm', signal: AbortSignal.timeout(5000),
  });
  let output = '';
  const collect = (async () => { for await (const chunk of handle.output) output += chunk.toString(); })();
  const [result, stream] = await Promise.allSettled([handle.done, collect]);
  if (stream.status === 'rejected') throw stream.reason;
  if (result.status === 'rejected') {
    if (output.includes('chdir(2) failed')) t.diagnostic('PTY failed to enter the launch directory');
    throw result.reason;
  }
  assert.deepEqual(targets, direct ? [['/usr/bin/direct-pty-fixture', '/work', [literal, String(exit)], 'kept']] : []);
  assert.equal(result.value.exitCode, exit);
  assert.equal(output.replaceAll('\r\n', '\n'), `cwd=${cwd}\narg=${literal}\nvalue=kept\n`);
});
