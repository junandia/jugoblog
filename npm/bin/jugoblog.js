#!/usr/bin/env node
'use strict';
/*
 * Launcher npm JuGoBlog.
 * Paket ini kecil: saat pertama jalan ia mengunduh binary resmi JuGoBlog
 * dari GitHub Release sesuai versi paket ini, memverifikasi sha256 dari
 * checksums.txt release, menyimpannya di cache pengguna, lalu menjalankan
 * binary tersebut dengan semua argumen diteruskan apa adanya.
 */
const fs = require('fs');
const os = require('os');
const path = require('path');
const https = require('https');
const crypto = require('crypto');
const { spawn } = require('child_process');

const pkg = require('../package.json');
const VERSION = pkg.version;
const REPO = 'junandia/jugoblog';

function assetName() {
  if (process.arch !== 'x64') return null;
  if (process.platform === 'linux') return 'jugoblog-linux-amd64';
  if (process.platform === 'win32') return 'jugoblog-windows-amd64.exe';
  return null;
}

function cacheDir() {
  if (process.env.JUGOBLOG_CACHE_DIR) return process.env.JUGOBLOG_CACHE_DIR;
  if (process.platform === 'win32') {
    const base = process.env.LOCALAPPDATA || path.join(os.homedir(), 'AppData', 'Local');
    return path.join(base, 'jugoblog', 'cache');
  }
  const base = process.env.XDG_CACHE_HOME || path.join(os.homedir(), '.cache');
  return path.join(base, 'jugoblog');
}

function download(url, dest) {
  return new Promise((resolve, reject) => {
    const req = https.get(url, { headers: { 'User-Agent': 'jugoblog-npm/' + VERSION } }, (res) => {
      if (res.statusCode >= 300 && res.statusCode < 400 && res.headers.location) {
        res.resume();
        download(res.headers.location, dest).then(resolve, reject);
        return;
      }
      if (res.statusCode !== 200) {
        res.resume();
        reject(new Error('Unduhan gagal: HTTP ' + res.statusCode + ' dari ' + url));
        return;
      }
      const out = fs.createWriteStream(dest);
      res.pipe(out);
      out.on('finish', () => out.close(resolve));
      out.on('error', reject);
    });
    req.on('error', reject);
  });
}

function sha256(file) {
  return new Promise((resolve, reject) => {
    const hash = crypto.createHash('sha256');
    const stream = fs.createReadStream(file);
    stream.on('data', (chunk) => hash.update(chunk));
    stream.on('end', () => resolve(hash.digest('hex')));
    stream.on('error', reject);
  });
}

async function ensureBinary(asset) {
  const dir = path.join(cacheDir(), VERSION);
  const binPath = path.join(dir, asset);
  if (fs.existsSync(binPath)) return binPath;

  fs.mkdirSync(dir, { recursive: true });
  const base = 'https://github.com/' + REPO + '/releases/download/v' + VERSION + '/';
  const tmpBin = binPath + '.download-' + process.pid;
  const tmpSums = path.join(dir, 'checksums.txt.download-' + process.pid);
  console.error('Mengunduh JuGoBlog v' + VERSION + ' (' + asset + ') dari GitHub Release...');
  try {
    await download(base + 'checksums.txt', tmpSums);
    await download(base + asset, tmpBin);
    const sums = fs.readFileSync(tmpSums, 'utf8');
    let expected = null;
    for (const line of sums.split(/\r?\n/)) {
      const m = line.trim().match(/^([0-9a-fA-F]{64})\s+\*?(.+)$/);
      if (m && path.basename(m[2].trim()) === asset) expected = m[1].toLowerCase();
    }
    if (!expected) throw new Error('Checksum untuk ' + asset + ' tidak ditemukan di checksums.txt release.');
    const actual = await sha256(tmpBin);
    if (actual !== expected) {
      throw new Error('Verifikasi sha256 gagal untuk ' + asset + '. Unduhan dibatalkan demi keamanan.');
    }
    fs.renameSync(tmpBin, binPath);
    if (process.platform !== 'win32') fs.chmodSync(binPath, 0o755);
    console.error('Terunduh dan terverifikasi: ' + binPath);
    return binPath;
  } finally {
    for (const f of [tmpBin, tmpSums]) {
      try { fs.unlinkSync(f); } catch (_) { /* sudah tidak ada */ }
    }
  }
}

async function main() {
  const asset = assetName();
  if (!asset) {
    console.error('JuGoBlog via npm saat ini hanya menyediakan binary Linux x64 dan Windows x64.');
    console.error('Platform kamu: ' + process.platform + ' ' + process.arch + ' (macOS belum ada asset release).');
    console.error('Alternatif: build dari source di https://github.com/' + REPO);
    process.exit(1);
  }
  const binPath = await ensureBinary(asset);
  const child = spawn(binPath, process.argv.slice(2), { stdio: 'inherit' });
  for (const sig of ['SIGINT', 'SIGTERM']) {
    process.on(sig, () => { try { child.kill(sig); } catch (_) { /* abaikan */ } });
  }
  child.on('error', (err) => {
    console.error('Gagal menjalankan binary JuGoBlog: ' + err.message);
    process.exit(1);
  });
  child.on('close', (code, signal) => {
    if (signal) {
      process.kill(process.pid, signal);
    } else {
      process.exit(code === null ? 1 : code);
    }
  });
}

main().catch((err) => {
  console.error(err.message);
  process.exit(1);
});
