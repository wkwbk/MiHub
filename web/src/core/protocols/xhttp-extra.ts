/**
 * VLESS xHTTP extra 字段双向映射。
 *
 * 字段表以 mihomo 的 common/convert/v.go 与 adapter/outbound/vless.go 为准。
 * 这里保持纯函数、不负责 URL 解析；除 REALITY 缺公钥的告警外不写日志，
 * 避免转换逻辑和 HTTP 细节互相牵扯。
 */

function isPlainObject(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value);
}

// mihomo 中这些字段最终按字符串读取，空串等同于“未配置”；
// 直接丢弃空值，避免生成会覆盖默认值的空配置。
function setNonEmptyString(
  source: Record<string, unknown>,
  sourceKey: string,
  target: Record<string, unknown>,
  targetKey: string,
) {
  const value = source[sourceKey];
  if (typeof value === 'string' && value !== '') {
    target[targetKey] = value;
  }
}

// mihomo 的头表是 map[string]string；extra 由外部 JSON 控制，
// 非字符串值会让整份配置解码失败，因此按字段类型不符处理并跳过。
function copyStringHeaders(headers: Record<string, unknown>): Record<string, string> {
  const result: Record<string, string> = {};
  for (const [key, value] of Object.entries(headers)) {
    if (typeof value === 'string') {
      result[key] = value;
    }
  }
  return result;
}

// Xray 的 StringList 同时接受数组与逗号分隔字符串（infra/conf/common.go），
// 两种形态都要保留；空列表视为未配置。
function readStringList(value: unknown): string[] | null {
  if (Array.isArray(value)) {
    const list = value.filter((item): item is string => typeof item === 'string' && item !== '');
    return list.length > 0 ? list : null;
  }
  if (typeof value === 'string' && value !== '') {
    const list = value
      .split(',')
      .map((item) => item.trim())
      .filter((item) => item !== '');
    return list.length > 0 ? list : null;
  }
  return null;
}

// Xray 的分包参数允许数字或区间字符串，mihomo 的配置层统一按字符串处理。
function setRangeField(
  source: Record<string, unknown>,
  sourceKey: string,
  target: Record<string, unknown>,
  targetKey: string,
) {
  const value = source[sourceKey];
  if (typeof value === 'string' && value !== '') {
    target[targetKey] = value;
  } else if (typeof value === 'number' && Number.isFinite(value)) {
    target[targetKey] = String(Math.trunc(value));
  }
}

function xmuxToReuseSettings(xmux: Record<string, unknown>): Record<string, unknown> {
  const reuse: Record<string, unknown> = {};
  const set = (sourceKey: string, targetKey: string) => {
    const value = xmux[sourceKey];
    if (typeof value === 'string') {
      if (value !== '') reuse[targetKey] = value;
    } else if (typeof value === 'number' && Number.isFinite(value)) {
      reuse[targetKey] = String(Math.trunc(value));
    }
  };
  set('maxConnections', 'max-connections');
  set('maxConcurrency', 'max-concurrency');
  set('cMaxReuseTimes', 'c-max-reuse-times');
  set('hMaxRequestTimes', 'h-max-request-times');
  set('hMaxReusableSecs', 'h-max-reusable-secs');
  // mihomo 把该值当整数秒读取，写成字符串会被拒绝。
  if (typeof xmux.hKeepAlivePeriod === 'number' && Number.isFinite(xmux.hKeepAlivePeriod)) {
    reuse['h-keep-alive-period'] = Math.trunc(xmux.hKeepAlivePeriod);
  }
  return reuse;
}

function parseDownloadSettings(settings: Record<string, unknown>): Record<string, unknown> {
  const ds: Record<string, unknown> = {};

  setNonEmptyString(settings, 'address', ds, 'server');
  if (typeof settings.port === 'number' && Number.isFinite(settings.port)) {
    ds.port = Math.trunc(settings.port);
  }

  // Xray 的 downloadSettings 是独立 StreamConfig，security 缺省即 none；
  // 这里只负责把“有 TLS / REALITY”映射为 true，false 由补偿步骤补齐。
  const security = typeof settings.security === 'string' ? settings.security.toLowerCase() : '';
  if (security === 'tls') {
    ds.tls = true;
    const tls = isPlainObject(settings.tlsSettings) ? settings.tlsSettings : null;
    if (tls) {
      setNonEmptyString(tls, 'serverName', ds, 'servername');
      setNonEmptyString(tls, 'fingerprint', ds, 'client-fingerprint');
      const alpn = readStringList(tls.alpn);
      if (alpn) ds.alpn = alpn;
      if (tls.allowInsecure === true) {
        ds['skip-cert-verify'] = true;
      }
    }
  } else if (security === 'reality') {
    ds.tls = true;
    // REALITY 下 Xray 只读 realitySettings；tlsSettings 即使存在也不参与握手。
    const reality = isPlainObject(settings.realitySettings) ? settings.realitySettings : {};
    setNonEmptyString(reality, 'serverName', ds, 'servername');
    setNonEmptyString(reality, 'fingerprint', ds, 'client-fingerprint');
    const publicKey = typeof reality.publicKey === 'string' ? reality.publicKey : '';
    if (publicKey !== '') {
      const realityOpts: Record<string, unknown> = { 'public-key': publicKey };
      setNonEmptyString(reality, 'shortId', realityOpts, 'short-id');
      ds['reality-opts'] = realityOpts;
    } else {
      // 声明 REALITY 却没有公钥时，显式清空比继承上行安全：
      // 否则会拿上行公钥握手，表现为“能建立连接但认证必然失败”。
      ds['reality-opts'] = { 'public-key': '' };
      console.warn('[MiHub] XHTTP downloadSettings security=reality 缺少 publicKey');
    }
  }

  const xhttp = isPlainObject(settings.xhttpSettings) ? settings.xhttpSettings : null;
  if (xhttp) {
    setNonEmptyString(xhttp, 'path', ds, 'path');
    setNonEmptyString(xhttp, 'host', ds, 'host');
    if (isPlainObject(xhttp.headers)) {
      const headers = copyStringHeaders(xhttp.headers);
      if (Object.keys(headers).length > 0) {
        ds.headers = headers;
      }
    }
    // 下行 extra 中只有 xmux 能独立于上行：padding/session/seq 是协议要求两端一致的字段，
    // mihomo 继承上行正好满足；其余字段属于客户端上行或服务端，没有下行语义。
    const xmux = isPlainObject(xhttp.extra) ? xhttp.extra.xmux : null;
    if (isPlainObject(xmux) && Object.keys(xmux).length > 0) {
      const reuse = xmuxToReuseSettings(xmux);
      if (Object.keys(reuse).length > 0) {
        ds['reuse-settings'] = reuse;
      }
    }
  }

  return ds;
}

/**
 * 解析 Xray extra JSON 对象为 mihomo xhttp-opts 附加字段。
 */
export function parseXhttpExtra(extra: unknown): Record<string, unknown> {
  const opts: Record<string, unknown> = {};
  if (!isPlainObject(extra)) return opts;

  if (extra.noGRPCHeader === true) {
    opts['no-grpc-header'] = true;
  }

  setNonEmptyString(extra, 'xPaddingBytes', opts, 'x-padding-bytes');
  if (typeof extra.xPaddingObfsMode === 'boolean') {
    opts['x-padding-obfs-mode'] = extra.xPaddingObfsMode;
  }
  setNonEmptyString(extra, 'xPaddingKey', opts, 'x-padding-key');
  setNonEmptyString(extra, 'xPaddingHeader', opts, 'x-padding-header');
  setNonEmptyString(extra, 'xPaddingPlacement', opts, 'x-padding-placement');
  setNonEmptyString(extra, 'xPaddingMethod', opts, 'x-padding-method');
  setNonEmptyString(extra, 'uplinkHTTPMethod', opts, 'uplink-http-method');

  // Xray 规范名是 sessionID*，但存量链接里仍有旧名；规范名优先，避免两者同时出现时行为不确定。
  if (typeof extra.sessionIDPlacement === 'string' && extra.sessionIDPlacement !== '') {
    opts['session-placement'] = extra.sessionIDPlacement;
  } else {
    setNonEmptyString(extra, 'sessionPlacement', opts, 'session-placement');
  }
  if (typeof extra.sessionIDKey === 'string' && extra.sessionIDKey !== '') {
    opts['session-key'] = extra.sessionIDKey;
  } else {
    setNonEmptyString(extra, 'sessionKey', opts, 'session-key');
  }
  setNonEmptyString(extra, 'sessionIDTable', opts, 'session-table');
  if (typeof extra.sessionIDLength === 'string' && extra.sessionIDLength !== '') {
    opts['session-length'] = extra.sessionIDLength;
  } else if (typeof extra.sessionIDLength === 'number' && Number.isFinite(extra.sessionIDLength)) {
    opts['session-length'] = String(Math.trunc(extra.sessionIDLength));
  }

  setNonEmptyString(extra, 'seqPlacement', opts, 'seq-placement');
  setNonEmptyString(extra, 'seqKey', opts, 'seq-key');
  setNonEmptyString(extra, 'uplinkDataPlacement', opts, 'uplink-data-placement');
  setNonEmptyString(extra, 'uplinkDataKey', opts, 'uplink-data-key');

  setRangeField(extra, 'uplinkChunkSize', opts, 'uplink-chunk-size');
  setRangeField(extra, 'scMaxEachPostBytes', opts, 'sc-max-each-post-bytes');
  setRangeField(extra, 'scMinPostsIntervalMs', opts, 'sc-min-posts-interval-ms');

  if (isPlainObject(extra.headers)) {
    const headers = copyStringHeaders(extra.headers);
    if (Object.keys(headers).length > 0) {
      opts.headers = headers;
    }
  }

  if (isPlainObject(extra.xmux) && Object.keys(extra.xmux).length > 0) {
    const reuse = xmuxToReuseSettings(extra.xmux);
    if (Object.keys(reuse).length > 0) {
      opts['reuse-settings'] = reuse;
    }
  }

  if (isPlainObject(extra.downloadSettings)) {
    const ds = parseDownloadSettings(extra.downloadSettings);
    if (Object.keys(ds).length > 0) {
      opts['download-settings'] = ds;
    }
  }

  return opts;
}

/**
 * 切断 mihomo 下行配置对上行 TLS / REALITY 字段的继承。
 *
 * Xray 的 downloadSettings 是独立 StreamConfig，缺省值不继承上行；mihomo 则在字段缺省时
 * 回退上行值。这里把缺省值写成显式值，让两边语义一致。
 */
export function applyDownloadInheritanceGuard(
  xhttpOpts: Record<string, unknown>,
  { upstreamReality }: { upstreamReality?: boolean } = {},
): Record<string, unknown> {
  const ds = xhttpOpts && xhttpOpts['download-settings'];
  if (!isPlainObject(ds)) return xhttpOpts;

  ds.tls = ds.tls === true;

  const realityOpts = ds['reality-opts'];
  const publicKey = isPlainObject(realityOpts) ? realityOpts['public-key'] : undefined;
  const downlinkReality = typeof publicKey === 'string' && publicKey !== '';
  if (!downlinkReality && upstreamReality) {
    // mihomo 只在 reality-opts 缺省时整份继承上行；空 public-key 会解析成 nil，
    // 是唯一能表达“下行不是 REALITY”的写法（空对象会触发结构解码报错）。
    ds['reality-opts'] = { 'public-key': '' };
  }

  if (!ds.tls) return xhttpOpts;

  // 上行常是 REALITY 伪装域名，其 SNI / ALPN 对下行 CDN 是错误值；
  // 空串与空数组在 mihomo 中同样是显式覆盖，不会回退上行。
  if (typeof ds.servername !== 'string') ds.servername = '';
  if (typeof ds['client-fingerprint'] !== 'string' || ds['client-fingerprint'] === '') {
    ds['client-fingerprint'] = 'chrome';
  }
  if (!Array.isArray(ds.alpn)) ds.alpn = [];
  if (typeof ds['skip-cert-verify'] !== 'boolean') ds['skip-cert-verify'] = false;

  return xhttpOpts;
}
