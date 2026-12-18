// Build the local domain screens against an immutable snapshot of the Console shared runtime.
// Never write into the source checkout or invoke a deployment script.
import { execFileSync } from 'node:child_process';
import { createRequire } from 'node:module';
import { fileURLToPath } from 'node:url';
import { cpSync, existsSync, mkdtempSync, rmSync, symlinkSync, writeFileSync } from 'node:fs';
import { join, resolve } from 'node:path';
import { tmpdir } from 'node:os';
import { revision, screens } from './upstream.mjs';

const here = fileURLToPath(new URL('.', import.meta.url));
const dir = mkdtempSync(join(tmpdir(), 'stand-web-'));
const work = join(dir, 'web');
const cmd = (program, args, cwd = dir) => execFileSync(program, args, { cwd, stdio: 'inherit' });
try {
  let repo = process.env.STAND_CONSOLE_SOURCE;
  if (!repo) {
    repo = join(dir, 'console');
    cmd('git', ['init', '-q', repo]);
    cmd('git', ['fetch', '--depth=1', 'https://github.com/friddle-self-recursive-agent/core_system_workservice.git', revision], repo);
  }
  const tar = join(dir, 'web.tar');
  cmd('git', ['archive', '-o', tar, revision, 'web'], repo);
  cmd('tar', ['xf', tar]);
  if (process.argv.includes('--sync')) {
    for (const name of screens) cpSync(join(work, 'src/screens', name), join(here, 'src/screens', name));
    cpSync(join(work, 'styles/console-workspace.css'), join(here, 'styles/console-workspace.css'));
    if (screens.includes('user-workbench.js')) cpSync(join(work, 'styles/user-workbench.css'), join(here, 'styles/user-workbench.css'));
  }
  for (const name of screens) if (!existsSync(join(here, 'src/screens', name))) throw Error('Missing ' + name);
  for (const name of ['src', 'styles']) cpSync(join(here, name), join(work, name), { recursive: true });
  if (process.env.STAND_BUILD_MODULES) symlinkSync(resolve(process.env.STAND_BUILD_MODULES), join(work, 'node_modules'), 'dir');
  else cmd('npm', ['ci', '--ignore-scripts', '--no-audit', '--no-fund'], work);
  const require = createRequire(join(work, 'package.json'));
  const { build } = require('esbuild');
  const { compile } = require('sass');
  const outdir = join(here, '../cmd/stand/public');
  const { outputFiles } = await build({
    absWorkingDir: work, entryPoints: ['src/stand.js'], outdir, bundle: true, format: 'esm', target: 'es2022',
    minify: true, charset: 'utf8', legalComments: 'eof', write: false,
    plugins: [{ name: 'theme', setup(builder) {
      builder.onLoad({ filter: /\.scss$/ }, ({ path }) => ({
        contents: compile(path, { loadPaths: [join(work, 'node_modules')], quietDeps: true,
          silenceDeprecations: ['import', 'global-builtin', 'color-functions', 'if-function'] }).css, loader: 'css',
      }));
    } }],
  });
  for (const file of outputFiles) writeFileSync(file.path, file.contents);
} finally {
  rmSync(dir, { recursive: true, force: true });
}
