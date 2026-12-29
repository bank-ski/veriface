#!/usr/bin/env node
// 本机托管 identity-face 采集页并把 /api 反代到本地 udpay，等价于 veriface-frontend 的 nginx 容器。
// 环境变量：PORT（默认 8080）、HOST（默认 127.0.0.1）、API_UPSTREAM（默认 http://127.0.0.1:8095）、
// STATIC_DIR（默认 web/identity-face/dist，需先执行 ./scripts/build_identity_face.sh 构建）。
import http from 'node:http';
import fs from 'node:fs';
import path from 'node:path';
import {fileURLToPath} from 'node:url';

const repoRoot = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..');
const host = process.env.HOST || '127.0.0.1';
const port = Number(process.env.PORT || 8080);
const staticDir = path.resolve(process.env.STATIC_DIR || path.join(repoRoot, 'web/identity-face/dist'));
const upstream = new URL(process.env.API_UPSTREAM || 'http://127.0.0.1:8095');
const indexFile = path.join(staticDir, 'index.html');

if (upstream.protocol !== 'http:') {
  console.error(`API_UPSTREAM 仅支持 http：${upstream.origin}`);
  process.exit(1);
}
if (!fs.existsSync(indexFile)) {
  console.error(`缺少采集页构建产物 ${indexFile}，请先执行 ./scripts/build_identity_face.sh`);
  process.exit(1);
}

const MIME = {
  '.html': 'text/html; charset=utf-8',
  '.js': 'text/javascript; charset=utf-8',
  '.mjs': 'text/javascript; charset=utf-8',
  '.css': 'text/css; charset=utf-8',
  '.json': 'application/json; charset=utf-8',
  '.map': 'application/json; charset=utf-8',
  '.svg': 'image/svg+xml',
  '.png': 'image/png',
  '.jpg': 'image/jpeg',
  '.jpeg': 'image/jpeg',
  '.gif': 'image/gif',
  '.webp': 'image/webp',
  '.ico': 'image/x-icon',
  '.woff': 'font/woff',
  '.woff2': 'font/woff2',
  '.ttf': 'font/ttf',
  '.eot': 'application/vnd.ms-fontobject',
  '.mp3': 'audio/mpeg',
  '.wav': 'audio/wav',
  '.ogg': 'audio/ogg',
  '.wasm': 'application/wasm',
  '.bin': 'application/octet-stream',
  '.txt': 'text/plain; charset=utf-8',
};

function sendFile(req, res, filePath) {
  const stat = fs.statSync(filePath);
  res.writeHead(200, {
    'Content-Type': MIME[path.extname(filePath).toLowerCase()] || 'application/octet-stream',
    'Content-Length': stat.size,
    // 与前端镜像口径一致：带哈希的静态资源长缓存，入口页不缓存
    'Cache-Control': filePath.startsWith(path.join(staticDir, 'assets') + path.sep)
      ? 'public, max-age=31536000, immutable'
      : 'no-cache',
  });
  if (req.method === 'HEAD') {
    res.end();
    return;
  }
  fs.createReadStream(filePath).pipe(res);
}

// 反代 /api：保留前台 Host/Origin，与生产 nginx 透传一致，便于 udpay 按配置的来源校验。
function proxyApi(req, res) {
  const headers = {...req.headers};
  headers['x-forwarded-for'] = req.socket.remoteAddress || '';
  headers['x-forwarded-proto'] = 'http';
  const proxyReq = http.request({
    hostname: upstream.hostname,
    port: Number(upstream.port) || 80,
    path: req.url,
    method: req.method,
    headers,
  }, proxyRes => {
    res.writeHead(proxyRes.statusCode || 502, proxyRes.headers);
    proxyRes.pipe(res);
  });
  proxyReq.on('error', err => {
    console.error(`反向代理失败 ${req.method} ${req.url}: ${err.message}`);
    if (!res.headersSent) {
      res.writeHead(502, {'Content-Type': 'application/json; charset=utf-8'});
    }
    res.end('{"error":"bad gateway"}');
  });
  req.pipe(proxyReq);
}

function handleStatic(req, res, pathname) {
  let decoded;
  try {
    decoded = decodeURIComponent(pathname);
  } catch {
    res.writeHead(400, {'Content-Type': 'text/plain; charset=utf-8'});
    res.end('bad request');
    return;
  }
  const target = path.join(staticDir, path.normalize(decoded));
  if (target !== staticDir && !target.startsWith(staticDir + path.sep)) {
    res.writeHead(403, {'Content-Type': 'text/plain; charset=utf-8'});
    res.end('forbidden');
    return;
  }
  if (fs.existsSync(target) && fs.statSync(target).isFile()) {
    sendFile(req, res, target);
    return;
  }
  // SPA 回退：/identity/face 等无扩展名路由返回入口页
  if (!path.extname(decoded)) {
    sendFile(req, res, indexFile);
    return;
  }
  res.writeHead(404, {'Content-Type': 'text/plain; charset=utf-8'});
  res.end('not found');
}

const server = http.createServer((req, res) => {
  const {pathname} = new URL(req.url || '/', `http://${host}:${port}`);
  if (pathname === '/healthz') {
    res.writeHead(200, {'Content-Type': 'text/plain; charset=utf-8'});
    res.end('ok\n');
    return;
  }
  if (pathname === '/api' || pathname.startsWith('/api/')) {
    proxyApi(req, res);
    return;
  }
  if (req.method !== 'GET' && req.method !== 'HEAD') {
    res.writeHead(405, {'Content-Type': 'text/plain; charset=utf-8'});
    res.end('method not allowed');
    return;
  }
  handleStatic(req, res, pathname);
});

server.on('error', err => {
  console.error(`采集页本地前端启动失败: ${err.message}`);
  process.exit(1);
});
server.listen(port, host, () => {
  console.log(`采集页本地前端已启动: http://${host}:${port} -> API ${upstream.origin}（静态目录 ${staticDir}）`);
});
