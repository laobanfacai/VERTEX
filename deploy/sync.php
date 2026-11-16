<?php
/**
 * VERTEX 配置同步 — 单文件远端（直连 .php，无需伪静态）。
 *
 * 作为一个「内容寻址 + 去重」的加密分片存储：VERTEX 把配置加密成若干分片推上来，
 * 迁移机子时再拉回导入。本文件不接触明文，也不持有任何密钥——所有分片都是
 * VERTEX 端用用户口令加密后的密文，这里只按 sha256 存取。
 *
 * 动作（?a=）：
 *   GET  a=ping                      -> {ok,store}
 *   GET  a=meta&slot=S               -> {ok,exists,manifest}
 *   POST a=have            body=json[] -> {ok,missing:[]}   // 返回本地缺失的分片键（增量用）
 *   POST a=put&k=SHA       body=raw   -> {ok}               // 存一个分片，校验 sha256
 *   POST a=commit&slot=S   body=json  -> {ok,size}          // 写清单 + 回收无引用分片
 *   GET  a=chunk&k=SHA               -> raw                 // 取一个分片
 *
 * 鉴权：?token= 或 请求头 X-Sync-Token，与下面的 TOKEN 常量恒定时间比较。
 * 迁移到别的机器：把本文件（连同 TOKEN）放到任意 PHP 站点子目录即可，store/ 会自动创建。
 */

// 部署时改成一个长随机串（与 VERTEX 后台「配置同步」里填的 Token 一致）。
// 仓库里不放真实 Token——线上文件请手工替换本常量。
const TOKEN = 'REPLACE_WITH_A_LONG_RANDOM_TOKEN';

// ---- 基础设施 ------------------------------------------------------------
error_reporting(0);
ini_set('display_errors', '0');
header('X-Content-Type-Options: nosniff');

function jout($code, $arr) {
    http_response_code($code);
    header('Content-Type: application/json; charset=utf-8');
    echo json_encode($arr, JSON_UNESCAPED_UNICODE);
    exit;
}

function provided_token() {
    if (!empty($_GET['token'])) return (string)$_GET['token'];
    $h = $_SERVER['HTTP_X_SYNC_TOKEN'] ?? '';
    return (string)$h;
}

if (!hash_equals(TOKEN, provided_token())) {
    jout(401, ['ok' => false, 'error' => 'unauthorized']);
}

$STORE  = __DIR__ . '/store';
$CHUNKS = $STORE . '/chunks';
$SLOTS  = $STORE . '/slots';
foreach ([$STORE, $CHUNKS, $SLOTS] as $d) {
    if (!is_dir($d)) @mkdir($d, 0700, true);
}
// 兜底：禁止目录被当作站点浏览（Apache 环境）。nginx 请在面板里给该子目录关目录索引。
$idx = $STORE . '/index.html';
if (!file_exists($idx)) @file_put_contents($idx, '');

function valid_sha($s) { return is_string($s) && preg_match('/^[0-9a-f]{64}$/', $s) === 1; }
function valid_slot($s) { return is_string($s) && preg_match('/^[A-Za-z0-9_-]{1,64}$/', $s) === 1; }

$a = $_GET['a'] ?? '';

// ---- ping ----------------------------------------------------------------
if ($a === 'ping') {
    jout(200, ['ok' => true, 'store' => is_writable($STORE)]);
}

// ---- meta ----------------------------------------------------------------
if ($a === 'meta') {
    $slot = $_GET['slot'] ?? 'default';
    if (!valid_slot($slot)) jout(400, ['ok' => false, 'error' => 'bad slot']);
    $f = $SLOTS . '/' . $slot . '.json';
    if (!is_file($f)) jout(200, ['ok' => true, 'exists' => false, 'manifest' => null]);
    $man = json_decode(@file_get_contents($f), true);
    if (!is_array($man)) jout(200, ['ok' => true, 'exists' => false, 'manifest' => null]);
    jout(200, ['ok' => true, 'exists' => true, 'manifest' => $man]);
}

// ---- have (增量比对) -----------------------------------------------------
if ($a === 'have') {
    $body = file_get_contents('php://input');
    $keys = json_decode($body, true);
    if (!is_array($keys)) jout(400, ['ok' => false, 'error' => 'bad body']);
    $missing = [];
    foreach ($keys as $k) {
        if (!valid_sha($k)) continue;
        if (!is_file($CHUNKS . '/' . $k)) $missing[] = $k;
    }
    jout(200, ['ok' => true, 'missing' => array_values($missing)]);
}

// ---- put (存分片) --------------------------------------------------------
if ($a === 'put') {
    $k = $_GET['k'] ?? '';
    if (!valid_sha($k)) jout(400, ['ok' => false, 'error' => 'bad key']);
    $data = file_get_contents('php://input');
    if ($data === false || strlen($data) === 0) jout(400, ['ok' => false, 'error' => 'empty body']);
    if (strlen($data) > 4 * 1024 * 1024) jout(413, ['ok' => false, 'error' => 'too large']);
    if (hash('sha256', $data) !== $k) jout(400, ['ok' => false, 'error' => 'sha mismatch']);
    $dst = $CHUNKS . '/' . $k;
    if (!is_file($dst)) {
        $tmp = $dst . '.' . bin2hex(random_bytes(6)) . '.tmp';
        if (@file_put_contents($tmp, $data) === false) jout(500, ['ok' => false, 'error' => 'write failed']);
        @rename($tmp, $dst);
    }
    jout(200, ['ok' => true]);
}

// ---- commit (写清单 + GC) ------------------------------------------------
if ($a === 'commit') {
    $slot = $_GET['slot'] ?? 'default';
    if (!valid_slot($slot)) jout(400, ['ok' => false, 'error' => 'bad slot']);
    $body = file_get_contents('php://input');
    $man = json_decode($body, true);
    if (!is_array($man) || !isset($man['chunks']) || !is_array($man['chunks'])) {
        jout(400, ['ok' => false, 'error' => 'bad manifest']);
    }
    // 校验引用的分片都在。
    foreach ($man['chunks'] as $c) {
        $k = $c['k'] ?? '';
        if (!valid_sha($k) || !is_file($CHUNKS . '/' . $k)) {
            jout(409, ['ok' => false, 'error' => 'missing chunk ' . substr((string)$k, 0, 12)]);
        }
    }
    $man['slot'] = $slot;
    $f = $SLOTS . '/' . $slot . '.json';
    $tmp = $f . '.' . bin2hex(random_bytes(6)) . '.tmp';
    if (@file_put_contents($tmp, json_encode($man, JSON_UNESCAPED_UNICODE)) === false) {
        jout(500, ['ok' => false, 'error' => 'write failed']);
    }
    @rename($tmp, $f);

    // GC：回收没有被任何 slot 清单引用的分片。
    $referenced = [];
    foreach (glob($SLOTS . '/*.json') ?: [] as $sf) {
        $m = json_decode(@file_get_contents($sf), true);
        if (!is_array($m) || empty($m['chunks'])) continue;
        foreach ($m['chunks'] as $c) {
            if (valid_sha($c['k'] ?? '')) $referenced[$c['k']] = true;
        }
    }
    $removed = 0;
    foreach (glob($CHUNKS . '/*') ?: [] as $cf) {
        $base = basename($cf);
        if (!valid_sha($base)) { // 清理遗留 .tmp 等
            if (substr($cf, -4) === '.tmp' && (time() - @filemtime($cf)) > 3600) @unlink($cf);
            continue;
        }
        if (empty($referenced[$base])) { @unlink($cf); $removed++; }
    }
    jout(200, ['ok' => true, 'size' => (int)($man['plain_size'] ?? 0), 'gc_removed' => $removed]);
}

// ---- chunk (取分片) ------------------------------------------------------
if ($a === 'chunk') {
    $k = $_GET['k'] ?? '';
    if (!valid_sha($k)) jout(400, ['ok' => false, 'error' => 'bad key']);
    $f = $CHUNKS . '/' . $k;
    if (!is_file($f)) jout(404, ['ok' => false, 'error' => 'not found']);
    header('Content-Type: application/octet-stream');
    header('Content-Length: ' . filesize($f));
    readfile($f);
    exit;
}

jout(400, ['ok' => false, 'error' => 'unknown action']);
