package core

import (
	"encoding/json"
	"math"
	"strings"
)

func isPlainObject(v any) (map[string]any, bool) {
	if v == nil {
		return nil, false
	}
	m, ok := v.(map[string]any)
	return m, ok && m != nil
}

func setNonEmptyString(src map[string]any, srcKey string, dst map[string]any, dstKey string) {
	if s, ok := src[srcKey].(string); ok && s != "" {
		dst[dstKey] = s
	}
}

func copyStringHeaders(src map[string]any) map[string]any {
	res := make(map[string]any)
	for k, v := range src {
		if s, ok := v.(string); ok {
			res[k] = s
		}
	}
	return res
}

func readStringList(v any) []string {
	switch tv := v.(type) {
	case []string:
		var list []string
		for _, item := range tv {
			if item != "" {
				list = append(list, item)
			}
		}
		if len(list) > 0 {
			return list
		}
	case []any:
		var list []string
		for _, item := range tv {
			if s, ok := item.(string); ok && s != "" {
				list = append(list, s)
			}
		}
		if len(list) > 0 {
			return list
		}
	case string:
		if tv != "" {
			var list []string
			for _, part := range strings.Split(tv, ",") {
				t := strings.TrimSpace(part)
				if t != "" {
					list = append(list, t)
				}
			}
			if len(list) > 0 {
				return list
			}
		}
	}
	return nil
}

func setRangeField(src map[string]any, srcKey string, dst map[string]any, dstKey string) {
	v := src[srcKey]
	if s, ok := v.(string); ok && s != "" {
		dst[dstKey] = s
		return
	}
	if f, ok := anyToFiniteFloat(v); ok {
		dst[dstKey] = anyToString(int64(math.Trunc(f)))
	}
}

func xmuxToReuseSettings(xmux map[string]any) map[string]any {
	reuse := make(map[string]any)
	set := func(srcKey, dstKey string) {
		v := xmux[srcKey]
		if s, ok := v.(string); ok {
			if s != "" {
				reuse[dstKey] = s
			}
		} else if f, ok := anyToFiniteFloat(v); ok {
			reuse[dstKey] = anyToString(int64(math.Trunc(f)))
		}
	}
	set("maxConnections", "max-connections")
	set("maxConcurrency", "max-concurrency")
	set("cMaxReuseTimes", "c-max-reuse-times")
	set("hMaxRequestTimes", "h-max-request-times")
	set("hMaxReusableSecs", "h-max-reusable-secs")
	if f, ok := anyToFiniteFloat(xmux["hKeepAlivePeriod"]); ok {
		reuse["h-keep-alive-period"] = int(math.Trunc(f))
	}
	return reuse
}

func parseDownloadSettings(settings map[string]any) map[string]any {
	ds := make(map[string]any)
	setNonEmptyString(settings, "address", ds, "server")
	if f, ok := anyToFiniteFloat(settings["port"]); ok {
		ds["port"] = int(math.Trunc(f))
	}

	sec := ""
	if s, ok := settings["security"].(string); ok {
		sec = strings.ToLower(s)
	}
	if sec == "tls" {
		ds["tls"] = true
		if tlsObj, ok := isPlainObject(settings["tlsSettings"]); ok {
			setNonEmptyString(tlsObj, "serverName", ds, "servername")
			setNonEmptyString(tlsObj, "fingerprint", ds, "client-fingerprint")
			if alpn := readStringList(tlsObj["alpn"]); len(alpn) > 0 {
				ds["alpn"] = alpn
			}
			if b, ok := tlsObj["allowInsecure"].(bool); ok && b {
				ds["skip-cert-verify"] = true
			}
		}
	} else if sec == "reality" {
		ds["tls"] = true
		reality, _ := isPlainObject(settings["realitySettings"])
		if reality == nil {
			reality = map[string]any{}
		}
		setNonEmptyString(reality, "serverName", ds, "servername")
		setNonEmptyString(reality, "fingerprint", ds, "client-fingerprint")
		pubKey, _ := reality["publicKey"].(string)
		if pubKey != "" {
			ro := map[string]any{"public-key": pubKey}
			setNonEmptyString(reality, "shortId", ro, "short-id")
			ds["reality-opts"] = ro
		} else {
			ds["reality-opts"] = map[string]any{"public-key": ""}
		}
	}

	if xhttp, ok := isPlainObject(settings["xhttpSettings"]); ok {
		setNonEmptyString(xhttp, "path", ds, "path")
		setNonEmptyString(xhttp, "host", ds, "host")
		if hdrs, ok := isPlainObject(xhttp["headers"]); ok {
			copied := copyStringHeaders(hdrs)
			if len(copied) > 0 {
				ds["headers"] = copied
			}
		}
		if extraObj, ok := isPlainObject(xhttp["extra"]); ok {
			if xmux, ok := isPlainObject(extraObj["xmux"]); ok && len(xmux) > 0 {
				if reuse := xmuxToReuseSettings(xmux); len(reuse) > 0 {
					ds["reuse-settings"] = reuse
				}
			}
		}
	}

	return ds
}

// ParseXhttpExtra converts Xray extra JSON object into mihomo xhttp-opts fields.
func ParseXhttpExtra(extra any) map[string]any {
	opts := make(map[string]any)
	m, ok := isPlainObject(extra)
	if !ok {
		return opts
	}

	if b, ok := m["noGRPCHeader"].(bool); ok && b {
		opts["no-grpc-header"] = true
	}

	setNonEmptyString(m, "xPaddingBytes", opts, "x-padding-bytes")
	if b, ok := m["xPaddingObfsMode"].(bool); ok {
		opts["x-padding-obfs-mode"] = b
	}
	setNonEmptyString(m, "xPaddingKey", opts, "x-padding-key")
	setNonEmptyString(m, "xPaddingHeader", opts, "x-padding-header")
	setNonEmptyString(m, "xPaddingPlacement", opts, "x-padding-placement")
	setNonEmptyString(m, "xPaddingMethod", opts, "x-padding-method")
	setNonEmptyString(m, "uplinkHTTPMethod", opts, "uplink-http-method")

	if s, ok := m["sessionIDPlacement"].(string); ok && s != "" {
		opts["session-placement"] = s
	} else {
		setNonEmptyString(m, "sessionPlacement", opts, "session-placement")
	}
	if s, ok := m["sessionIDKey"].(string); ok && s != "" {
		opts["session-key"] = s
	} else {
		setNonEmptyString(m, "sessionKey", opts, "session-key")
	}
	setNonEmptyString(m, "sessionIDTable", opts, "session-table")
	if s, ok := m["sessionIDLength"].(string); ok && s != "" {
		opts["session-length"] = s
	} else if f, ok := anyToFiniteFloat(m["sessionIDLength"]); ok {
		opts["session-length"] = anyToString(int64(math.Trunc(f)))
	}

	setNonEmptyString(m, "seqPlacement", opts, "seq-placement")
	setNonEmptyString(m, "seqKey", opts, "seq-key")
	setNonEmptyString(m, "uplinkDataPlacement", opts, "uplink-data-placement")
	setNonEmptyString(m, "uplinkDataKey", opts, "uplink-data-key")

	setRangeField(m, "uplinkChunkSize", opts, "uplink-chunk-size")
	setRangeField(m, "scMaxEachPostBytes", opts, "sc-max-each-post-bytes")
	setRangeField(m, "scMinPostsIntervalMs", opts, "sc-min-posts-interval-ms")

	if hdrs, ok := isPlainObject(m["headers"]); ok {
		copied := copyStringHeaders(hdrs)
		if len(copied) > 0 {
			opts["headers"] = copied
		}
	}

	if xmux, ok := isPlainObject(m["xmux"]); ok && len(xmux) > 0 {
		if reuse := xmuxToReuseSettings(xmux); len(reuse) > 0 {
			opts["reuse-settings"] = reuse
		}
	}

	if dsObj, ok := isPlainObject(m["downloadSettings"]); ok {
		if ds := parseDownloadSettings(dsObj); len(ds) > 0 {
			opts["download-settings"] = ds
		}
	}

	return opts
}

// ApplyDownloadInheritanceGuard cuts mihomo's fallback inheritance for download-settings.
func ApplyDownloadInheritanceGuard(xhttpOpts map[string]any, upstreamReality bool) map[string]any {
	if xhttpOpts == nil {
		return xhttpOpts
	}
	ds, ok := isPlainObject(xhttpOpts["download-settings"])
	if !ok {
		return xhttpOpts
	}

	tlsVal, _ := ds["tls"].(bool)
	ds["tls"] = tlsVal

	ro, _ := isPlainObject(ds["reality-opts"])
	pubKey := ""
	if ro != nil {
		pubKey, _ = ro["public-key"].(string)
	}
	downlinkReality := pubKey != ""
	if !downlinkReality && upstreamReality {
		ds["reality-opts"] = map[string]any{"public-key": ""}
	}

	if !tlsVal {
		return xhttpOpts
	}

	if _, ok := ds["servername"].(string); !ok {
		ds["servername"] = ""
	}
	if fp, ok := ds["client-fingerprint"].(string); !ok || fp == "" {
		ds["client-fingerprint"] = "chrome"
	}
	switch ds["alpn"].(type) {
	case []string:
	case []any:
	default:
		ds["alpn"] = []string{}
	}
	if _, ok := ds["skip-cert-verify"].(bool); !ok {
		ds["skip-cert-verify"] = false
	}
	return xhttpOpts
}

func reuseSettingsToXmuxOrdered(reuse map[string]any) *OrderedObject {
	xmux := &OrderedObject{}
	set := func(srcKey, dstKey string) {
		v := reuse[srcKey]
		if s, ok := v.(string); ok {
			if s != "" {
				xmux.Set(dstKey, s)
			}
		} else if f, ok := anyToFiniteFloat(v); ok {
			xmux.Set(dstKey, anyToString(int64(math.Trunc(f))))
		}
	}
	set("max-connections", "maxConnections")
	set("max-concurrency", "maxConcurrency")
	set("c-max-reuse-times", "cMaxReuseTimes")
	set("h-max-request-times", "hMaxRequestTimes")
	set("h-max-reusable-secs", "hMaxReusableSecs")
	if f, ok := anyToFiniteFloat(reuse["h-keep-alive-period"]); ok {
		xmux.Set("hKeepAlivePeriod", int(math.Trunc(f)))
	}
	return xmux
}

func serializeDownloadSettingsOrdered(ds map[string]any, upstream map[string]any) *OrderedObject {
	out := &OrderedObject{}

	server, _ := ds["server"].(string)
	if server == "" && upstream != nil {
		server, _ = upstream["server"].(string)
	}
	if server != "" {
		out.Set("address", server)
	}

	var portVal int
	var hasPort bool
	if f, ok := anyToFiniteFloat(ds["port"]); ok {
		portVal = int(math.Trunc(f))
		hasPort = true
	} else if upstream != nil {
		if f, ok := anyToFiniteFloat(upstream["port"]); ok {
			portVal = int(math.Trunc(f))
			hasPort = true
		}
	}
	if hasPort {
		out.Set("port", portVal)
	}

	dsReality, _ := isPlainObject(ds["reality-opts"])
	dsPublicKey := ""
	if dsReality != nil {
		dsPublicKey, _ = dsReality["public-key"].(string)
	}
	var upstreamReality map[string]any
	if upstream != nil {
		if ro, ok := isPlainObject(upstream["realityOpts"]); ok {
			if pk, ok := ro["public-key"].(string); ok && pk != "" {
				upstreamReality = ro
			}
		}
	}

	effectiveTls := false
	if b, ok := ds["tls"].(bool); ok {
		effectiveTls = b
	} else if upstream != nil {
		if b, ok := upstream["tls"].(bool); ok {
			effectiveTls = b
		}
	}

	effectiveServerName := ""
	if s, ok := ds["servername"].(string); ok {
		effectiveServerName = s
	} else if upstream != nil {
		if s, ok := upstream["servername"].(string); ok {
			effectiveServerName = s
		}
	}

	effectiveFingerprint := ""
	if s, ok := ds["client-fingerprint"].(string); ok {
		effectiveFingerprint = s
	} else if upstream != nil {
		if s, ok := upstream["clientFingerprint"].(string); ok {
			effectiveFingerprint = s
		}
	}

	var effectiveAlpn []string
	var hasEffectiveAlpn bool
	if alpn := readStringListAllowEmpty(ds["alpn"]); alpn != nil {
		effectiveAlpn = alpn
		hasEffectiveAlpn = true
	} else if upstream != nil {
		if alpn := readStringListAllowEmpty(upstream["alpn"]); alpn != nil {
			effectiveAlpn = alpn
			hasEffectiveAlpn = true
		}
	}

	effectiveSkipCertVerify := false
	if b, ok := ds["skip-cert-verify"].(bool); ok {
		effectiveSkipCertVerify = b
	} else if upstream != nil {
		if b, ok := upstream["skipCertVerify"].(bool); ok {
			effectiveSkipCertVerify = b
		}
	}

	security := "none"
	if dsReality != nil {
		if dsPublicKey != "" {
			security = "reality"
		} else if effectiveTls {
			security = "tls"
		}
	} else if upstreamReality != nil {
		security = "reality"
	} else if effectiveTls {
		security = "tls"
	}

	if security == "reality" {
		out.Set("security", "reality")
		rs := &OrderedObject{}
		if dsPublicKey != "" && dsReality != nil {
			rs.Set("publicKey", dsPublicKey)
			if s, ok := dsReality["short-id"].(string); ok && s != "" {
				rs.Set("shortId", s)
			}
		} else if upstreamReality != nil {
			rs.Set("publicKey", upstreamReality["public-key"])
			if s, ok := upstreamReality["short-id"].(string); ok && s != "" {
				rs.Set("shortId", s)
			}
		}
		if effectiveServerName != "" {
			rs.Set("serverName", effectiveServerName)
		}
		if effectiveFingerprint != "" && effectiveFingerprint != "chrome" {
			rs.Set("fingerprint", effectiveFingerprint)
		}
		out.Set("realitySettings", rs)
	} else if security == "tls" {
		out.Set("security", "tls")
		ts := &OrderedObject{}
		if effectiveServerName != "" {
			ts.Set("serverName", effectiveServerName)
		}
		if effectiveFingerprint != "" && effectiveFingerprint != "chrome" {
			ts.Set("fingerprint", effectiveFingerprint)
		}
		if hasEffectiveAlpn && len(effectiveAlpn) > 0 {
			var filtered []string
			for _, item := range effectiveAlpn {
				if item != "" {
					filtered = append(filtered, item)
				}
			}
			if len(filtered) > 0 {
				ts.Set("alpn", filtered)
			}
		}
		if effectiveSkipCertVerify {
			ts.Set("allowInsecure", true)
		}
		if len(ts.Pairs) > 0 {
			out.Set("tlsSettings", ts)
		}
	}

	xs := &OrderedObject{}
	if s, ok := ds["path"].(string); ok && s != "" {
		xs.Set("path", s)
	}
	if s, ok := ds["host"].(string); ok && s != "" {
		xs.Set("host", s)
	}
	if hdrs, ok := isPlainObject(ds["headers"]); ok {
		copied := copyStringHeaders(hdrs)
		for k := range copied {
			if strings.EqualFold(k, "host") {
				delete(copied, k)
			}
		}
		if len(copied) > 0 {
			xs.Set("headers", copied)
		}
	}
	if reuse, ok := isPlainObject(ds["reuse-settings"]); ok && len(reuse) > 0 {
		xmux := reuseSettingsToXmuxOrdered(reuse)
		if len(xmux.Pairs) > 0 {
			extraWrap := &OrderedObject{}
			extraWrap.Set("xmux", xmux)
			xs.Set("extra", extraWrap)
		}
	}
	if len(xs.Pairs) > 0 {
		out.Set("xhttpSettings", xs)
	}

	if len(out.Pairs) > 0 {
		out.Set("network", "xhttp")
	}
	return out
}

func readStringListAllowEmpty(v any) []string {
	switch tv := v.(type) {
	case []string:
		if tv == nil {
			return nil
		}
		return tv
	case []any:
		res := make([]string, 0, len(tv))
		for _, item := range tv {
			if s, ok := item.(string); ok {
				res = append(res, s)
			}
		}
		return res
	}
	return nil
}

// SerializeXhttpExtra serializes mihomo xhttp-opts back into Xray extra JSON preserving exact key order.
func SerializeXhttpExtra(xhttpOpts map[string]any, upstream map[string]any) *OrderedObject {
	if xhttpOpts == nil {
		return nil
	}
	extra := &OrderedObject{}
	getStr := func(srcKey, dstKey string) {
		if s, ok := xhttpOpts[srcKey].(string); ok && s != "" {
			extra.Set(dstKey, s)
		}
	}
	getStrOrNum := func(srcKey, dstKey string) {
		v := xhttpOpts[srcKey]
		if s, ok := v.(string); ok && s != "" {
			extra.Set(dstKey, s)
		} else if f, ok := anyToFiniteFloat(v); ok {
			extra.Set(dstKey, anyToString(int64(math.Trunc(f))))
		}
	}

	if b, ok := xhttpOpts["no-grpc-header"].(bool); ok && b {
		extra.Set("noGRPCHeader", true)
	}
	getStrOrNum("x-padding-bytes", "xPaddingBytes")
	if b, ok := xhttpOpts["x-padding-obfs-mode"].(bool); ok {
		extra.Set("xPaddingObfsMode", b)
	}
	getStr("x-padding-key", "xPaddingKey")
	getStr("x-padding-header", "xPaddingHeader")
	getStr("x-padding-placement", "xPaddingPlacement")
	getStr("x-padding-method", "xPaddingMethod")
	getStr("uplink-http-method", "uplinkHTTPMethod")

	getStr("session-placement", "sessionIDPlacement")
	getStr("session-key", "sessionIDKey")
	getStr("session-table", "sessionIDTable")
	getStrOrNum("session-length", "sessionIDLength")

	getStr("seq-placement", "seqPlacement")
	getStr("seq-key", "seqKey")
	getStr("uplink-data-placement", "uplinkDataPlacement")
	getStr("uplink-data-key", "uplinkDataKey")

	getStrOrNum("uplink-chunk-size", "uplinkChunkSize")
	getStrOrNum("sc-max-each-post-bytes", "scMaxEachPostBytes")
	getStrOrNum("sc-min-posts-interval-ms", "scMinPostsIntervalMs")

	if hdrs, ok := isPlainObject(xhttpOpts["headers"]); ok {
		copied := copyStringHeaders(hdrs)
		for k := range copied {
			if strings.EqualFold(k, "host") {
				delete(copied, k)
			}
		}
		if len(copied) > 0 {
			extra.Set("headers", copied)
		}
	}

	if reuse, ok := isPlainObject(xhttpOpts["reuse-settings"]); ok && len(reuse) > 0 {
		xmux := reuseSettingsToXmuxOrdered(reuse)
		if len(xmux.Pairs) > 0 {
			extra.Set("xmux", xmux)
		}
	}

	if dsObj, ok := isPlainObject(xhttpOpts["download-settings"]); ok {
		ds := serializeDownloadSettingsOrdered(dsObj, upstream)
		if len(ds.Pairs) > 0 {
			extra.Set("downloadSettings", ds)
		}
	}

	if len(extra.Pairs) == 0 {
		return nil
	}
	return extra
}

// MarshalOrderedJSON encodes an OrderedObject without HTML escaping.
func MarshalOrderedJSON(o *OrderedObject) (string, error) {
	b, err := json.Marshal(o)
	if err != nil {
		return "", err
	}
	return string(b), nil
}
