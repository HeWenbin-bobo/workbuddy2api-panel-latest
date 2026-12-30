#!/usr/bin/env node
'use strict';
// 外部设备令牌供给器（X-Device-Token）：调用官方 WorkBuddy 桌面端自带的
// native/turing-sdk 生成 v3:... 令牌，原子写文件或推送给面板 API。
//
// 本仓库不内置、不下载官方 SDK / Node / Wine；请从自己已安装的官方桌面端目录
// 拷贝 native/turing-sdk（以及 Windows 版 node.exe）。外部每 3–4 分钟跑一次。
//
// 用法：
//   node generate.cjs --sdk <turing-sdk目录> --out <令牌文件>
//   node generate.cjs --sdk <...> --push http://127.0.0.1:7863 --api-key <面板api_key> [--uid <uid>] [--ttl 600]
//   node generate.cjs --sdk <...> --out <文件> --push <url> --api-key <key>   # 两者都做
// 可选：--channel 109144 --product WorkBuddy --version 5.13.2
//
// 安全：令牌只写入文件或 HTTPS 请求头，永不打印到 stdout/stderr。
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { execFileSync } = require('node:child_process');

const envMax = Number(process.env.DEVICE_TOKEN_MAX_LEN);
const MAX_LEN = Number.isFinite(envMax) && envMax >= 1024 && envMax <= 1048576 ? Math.floor(envMax) : 131072; // 默认 128 KiB（与网关默认 device_token_max_len 一致；网关推送按实例上限复检）

function parseArgs(argv) {
  const out = {};
  for (let i = 0; i < argv.length; i++) {
    const a = argv[i];
    if (!a.startsWith('--')) continue;
    const eq = a.indexOf('=');
    if (eq > 0) {
      out[a.slice(2, eq)] = a.slice(eq + 1);
    } else {
      const next = argv[i + 1];
      out[a.slice(2)] = next && !next.startsWith('--') ? (i++, next) : 'true';
    }
  }
  return out;
}

function validToken(tok) {
  if (typeof tok !== 'string') return false;
  const t = tok.trim();
  if (!t || t.length > MAX_LEN) return false;
  for (let i = 0; i < t.length; i++) {
    const c = t.charCodeAt(i);
    if (c < 0x21 || c > 0x7e) return false;
  }
  return true;
}

// 宿主消息泵 C 源码：与 internal/upstream/device_token_pump.go 的
// deviceTokenCFPumpSource / deviceTokenWinPumpSource 同源。
// 原因：TuringShield 的异步完成回调挂在宿主 UI 循环（macOS CFRunLoop / Windows 消息队列）上，
// 纯 node 由 libuv 驱动不会推这两个循环，独立脚本直接 `node generate.cjs` 在 macOS 上会空等超时
// （对照 justinhub 428b4fa6）。现场编译成临时 .node 插件，15ms 推一次；没有编译器/编译失败自动回落无泵。
const CF_PUMP_SOURCE = `#include <CoreFoundation/CoreFoundation.h>
#include <stddef.h>
#include <stdint.h>

typedef struct napi_env__* napi_env;
typedef struct napi_value__* napi_value;
typedef struct napi_callback_info__* napi_callback_info;
typedef napi_value (*napi_callback)(napi_env, napi_callback_info);

extern int napi_create_function(napi_env env, const char* utf8name, size_t length, napi_callback cb, void* data, napi_value* result);
extern int napi_set_named_property(napi_env env, napi_value object, const char* utf8name, napi_value value);
extern int napi_get_undefined(napi_env env, napi_value* result);

static napi_value Pump(napi_env env, napi_callback_info info) {
    (void)info;
    CFRunLoopRunInMode(kCFRunLoopDefaultMode, 0.02, false);
    napi_value undef = NULL;
    napi_get_undefined(env, &undef);
    return undef;
}

__attribute__((visibility("default")))
napi_value napi_register_module_v1(napi_env env, napi_value exports) {
    napi_value fn = NULL;
    napi_create_function(env, "pump", 4, Pump, NULL, &fn);
    napi_set_named_property(env, exports, "pump", fn);
    return exports;
}`;

const WIN_PUMP_SOURCE = `#include <windows.h>
#include <stddef.h>
#include <stdint.h>

typedef struct napi_env__* napi_env;
typedef struct napi_value__* napi_value;
typedef struct napi_callback_info__* napi_callback_info;
typedef napi_value (*napi_callback)(napi_env, napi_callback_info);

typedef int (*napi_create_function_fn)(napi_env, const char*, size_t, napi_callback, void*, napi_value*);
typedef int (*napi_set_named_property_fn)(napi_env, napi_value, const char*, napi_value);
typedef int (*napi_get_undefined_fn)(napi_env, napi_value*);

static napi_create_function_fn p_create_function = NULL;
static napi_set_named_property_fn p_set_named_property = NULL;
static napi_get_undefined_fn p_get_undefined = NULL;

static void resolve_napi_from(HMODULE mod) {
    if (!mod) return;
    if (!p_create_function) {
        p_create_function = (napi_create_function_fn)(void*)GetProcAddress(mod, "napi_create_function");
    }
    if (!p_set_named_property) {
        p_set_named_property = (napi_set_named_property_fn)(void*)GetProcAddress(mod, "napi_set_named_property");
    }
    if (!p_get_undefined) {
        p_get_undefined = (napi_get_undefined_fn)(void*)GetProcAddress(mod, "napi_get_undefined");
    }
}

static void resolve_napi(void) {
    resolve_napi_from(GetModuleHandleW(NULL));
    if (!p_create_function) resolve_napi_from(GetModuleHandleW(L"node.dll"));
}

static napi_value Pump(napi_env env, napi_callback_info info) {
    MSG msg;
    int pumped = 0;
    (void)info;
    while (pumped < 256 && PeekMessageW(&msg, NULL, 0, 0, PM_REMOVE)) {
        TranslateMessage(&msg);
        DispatchMessageW(&msg);
        pumped++;
    }
    napi_value undef = NULL;
    if (p_get_undefined) p_get_undefined(env, &undef);
    return undef;
}

__declspec(dllexport)
napi_value napi_register_module_v1(napi_env env, napi_value exports) {
    napi_value fn = NULL;
    resolve_napi();
    if (p_create_function) p_create_function(env, "pump", 4, Pump, NULL, &fn);
    if (p_set_named_property && fn) p_set_named_property(env, exports, "pump", fn);
    return exports;
}`;

function compileMessagePump(workDir) {
  try {
    if (process.platform === 'darwin') {
      const arch = process.arch === 'arm64' ? 'arm64' : (process.arch === 'x64' ? 'x86_64' : '');
      if (!arch) return '';
      const src = path.join(workDir, 'cfpump.c');
      const out = path.join(workDir, 'pump.node');
      fs.writeFileSync(src, CF_PUMP_SOURCE);
      execFileSync('clang', ['-arch', arch, '-bundle', '-undefined', 'dynamic_lookup', '-O2',
        '-framework', 'CoreFoundation', '-o', out, src],
      { timeout: 20000, stdio: 'ignore', windowsHide: true });
      if (fs.existsSync(out) && fs.statSync(out).size > 0) return out;
    } else if (process.platform === 'win32') {
      const src = path.join(workDir, 'winpump.c');
      const out = path.join(workDir, 'pump.node');
      fs.writeFileSync(src, WIN_PUMP_SOURCE);
      const attempts = [
        ['cl', ['/nologo', '/O2', '/LD', '/DUNICODE', '/D_UNICODE', '/Fe:' + out, src, 'user32.lib']],
        ['clang-cl', ['/nologo', '/O2', '/LD', '/DUNICODE', '/D_UNICODE', '/Fe:' + out, src, 'user32.lib']],
        // 兼容 Linux Wine 下跑 Windows node.exe：宿主 PATH 有 mingw 交叉编译器时同样能编出 PE 插件。
        ['x86_64-w64-mingw32-gcc', ['-shared', '-O2', '-o', out, src]],
      ];
      for (const [bin, args] of attempts) {
        try {
          execFileSync(bin, args, { timeout: 20000, stdio: 'ignore', windowsHide: true });
          if (fs.existsSync(out) && fs.statSync(out).size > 0) return out;
        } catch {}
      }
    }
  } catch {}
  return '';
}

// 国内 turing-sdk 变体与渠道号防呆（对照 Go 内置供给器 checkDomesticSDKVariant 与 hub #271 事故：
// 国内 SDK 误配海外渠道号 channelId=400111 会生成渠道错误的设备令牌，随后 12153 被吊销）。
function assertDomesticSDKVariant(sdkDir, channel) {
  const candidates = [
    path.join(sdkDir, 'turing-sdk-variant.json'),
    path.join(sdkDir, 'build', 'Release', 'turing-sdk-variant.json'),
  ];
  for (const f of candidates) {
    if (!fs.existsSync(f)) continue;
    const raw = fs.readFileSync(f, 'utf8');
    const keys = raw.match(/"variant"\s*:/g) || [];
    if (keys.length > 1) {
      throw new Error('invalid turing-sdk-variant.json: duplicate "variant" key in ' + f);
    }
    let parsed = null;
    try { parsed = JSON.parse(raw); } catch { throw new Error('invalid turing-sdk-variant.json JSON: ' + f); }
    if (!parsed || parsed.variant !== 'domestic') {
      throw new Error('SDK variant mismatch: expected variant="domestic", got ' + String(parsed && parsed.variant) +
        ' — refusing to generate CN domestic device token from non-domestic SDK (' + f + ')');
    }
  }
  // 不得用国内 SDK/国内默认渠道搭配海外渠道号（400xxx，如 400111/400101）。
  const ch = String(channel == null ? '' : channel).trim();
  if (ch.startsWith('400')) {
    throw new Error('channel mismatch: channel=' + ch + ' looks like an overseas channel while using domestic SDK; ' +
      'refusing to configure domestic SDK with overseas channelId (use domestic channel such as 109144)');
  }
}

async function fetchToken({ sdkDir, channel, product, version, timeoutMs }) {
  assertDomesticSDKVariant(sdkDir, channel);
  // 与内置供给器同口径：优先官方 index.cjs；国内客户端可能只有原生模块（社区实测缺
  // index.cjs），此时直载 build/Release/turing_sdk.node。
  const shim = path.join(sdkDir, 'index.cjs');
  const native = path.join(sdkDir, 'build', 'Release', 'turing_sdk.node');
  let entry = null;
  if (fs.existsSync(shim)) entry = shim;
  else if (fs.existsSync(native)) entry = native;
  if (!entry) throw new Error('SDK 目录缺少 index.cjs 与 build/Release/turing_sdk.node: ' + sdkDir);
  const binding = require(entry);
  if (typeof binding.isSupported === 'function' && !binding.isSupported()) {
    const why = typeof binding.getLoadError === 'function' ? binding.getLoadError() : 'unsupported';
    throw new Error('SDK 不支持当前平台: ' + why);
  }
  if (typeof binding.configure !== 'function' || typeof binding.fetchDeviceToken !== 'function') {
    throw new Error('SDK 缺少 configure / fetchDeviceToken');
  }
  // 与内置供给器一致：第 4 参 false 关闭 SDK 系统钥匙串写入（不改写桌面端本机凭据）。
  binding.configure(Number(channel), product, version, false);
  const pumpDir = fs.mkdtempSync(path.join(os.tmpdir(), 'wb-turing-pump-'));
  let timer = null;
  try {
    const pumpPath = compileMessagePump(pumpDir);
    let pump = null;
    if (pumpPath) { try { pump = require(pumpPath).pump; } catch {} }
    if (typeof pump === 'function') {
      timer = setInterval(() => { try { pump(); } catch {} }, 15);
      if (typeof timer.unref === 'function') timer.unref();
    }
    const token = await binding.fetchDeviceToken({
      usingCachedMessage: true,
      includesOutdatedMessage: true,
      includesDeviceInfo: true,
      // 与内置供给器一致：SDK 内部超时比外层看门狗提前 2s，保证先拿到 SDK 错误返回。
      timeoutMs: Math.max(1000, timeoutMs - 2000),
    });
    const t = typeof token === 'string' ? token.trim() : '';
    if (!validToken(t)) throw new Error('SDK 返回空令牌或非法字符');
    return t;
  } finally {
    if (timer) clearInterval(timer);
    try { fs.rmSync(pumpDir, { recursive: true, force: true }); } catch {}
  }
}

function writeAtomic(file, token) {
  fs.mkdirSync(path.dirname(path.resolve(file)), { recursive: true });
  const tmp = `${file}.${process.pid}.tmp`;
  fs.writeFileSync(tmp, token + '\n', { mode: 0o600 });
  fs.renameSync(tmp, file);
}

async function pushToken({ base, apiKey, uid, token, ttl, timeoutMs }) {
  const url = base.replace(/\/+$/, '') + (uid ? `/panel/api/accounts/${encodeURIComponent(uid)}/device_token` : '/panel/api/device_token');
  const body = { token };
  if (ttl > 0) body.ttl_seconds = ttl;
  const res = await fetch(url, {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json', Authorization: 'Bearer ' + apiKey },
    body: JSON.stringify(body),
    signal: AbortSignal.timeout(timeoutMs),
  });
  const text = await res.text();
  if (!res.ok) throw new Error(`面板 API ${res.status}: ${text.slice(0, 200)}`);
  return text;
}

async function main() {
  const args = parseArgs(process.argv.slice(2));
  if (args.help || (!args.sdk && !args.out && !args.push)) {
    process.stdout.write(fs.readFileSync(__filename, 'utf8').split('\n').slice(1, 16).join('\n') + '\n');
    return;
  }
  const sdkDir = args.sdk || process.env.WB_TURING_SDK_DIR;
  if (!sdkDir) throw new Error('缺少 --sdk（官方桌面端 native/turing-sdk 目录）');
  if (!args.out && !args.push) throw new Error('需要 --out 或 --push 至少一个');
  if (args.push && !args['api-key']) throw new Error('--push 需要 --api-key');

  const timeoutMs = Number(args['timeout-ms'] || 15000);
  // 进程级看门狗：SDK 内部 promise 若不 settle（例如无泵环境下回调悬挂），保证超时退出而非永久挂起。
  // 注意绝不能 unref：await 一个悬挂 Promise 时事件循环没有任何活跃句柄，unref 后 Node 会立刻以 exit 0 假绿退出！
  // 正常完成/失败在 finally 中 clearTimeout 取消看门狗，不拖慢正常退出。
  const watchdog = setTimeout(() => {
    process.stderr.write('device token failed: 超时（宿主消息泵不可用或 SDK 未在期限内回调）\n');
    process.exit(2);
  }, timeoutMs);
  let token;
  try {
    token = await fetchToken({
      sdkDir,
      channel: args.channel || process.env.WB_TURING_CHANNEL || '109144',
      product: args.product || process.env.WB_TURING_PRODUCT || 'WorkBuddy',
      version: args.version || process.env.WB_TURING_VERSION || '5.13.2',
      timeoutMs,
    });
  } finally {
    clearTimeout(watchdog);
  }
  let wrote = '';
  if (args.out) {
    writeAtomic(args.out, token);
    wrote = '文件 ' + args.out;
  }
  if (args.push) {
    await pushToken({
      base: args.push,
      apiKey: args['api-key'],
      uid: args.uid || '',
      token,
      ttl: Number(args.ttl || 0),
      timeoutMs,
    });
    wrote += (wrote ? ' + ' : '') + (args.uid ? '推送账号 ' + args.uid : '推送全局');
  }
  // 只输出长度，不输出令牌正文。
  process.stdout.write(`device token ok: len=${token.length} -> ${wrote}\n`);
}

main().catch((err) => {
  process.stderr.write('device token failed: ' + (err && err.message ? err.message : String(err)) + '\n');
  process.exit(1);
});
