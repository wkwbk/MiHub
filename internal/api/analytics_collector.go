package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/wkwbk/MiHub/internal/auth"
	"github.com/wkwbk/MiHub/internal/geoip"
	"github.com/wkwbk/MiHub/internal/repo"
	"github.com/wkwbk/MiHub/internal/subscription"
)

type trustedCFGeo struct {
	CountryCode string
	Region      string
	City        string
	Lat         float64
	Lon         float64
	Timezone    string
}

func extractTrustedCFGeo(r *http.Request) trustedCFGeo {
	if r == nil || !auth.IsTrustedProxyRequest(r) {
		return trustedCFGeo{}
	}
	cc := strings.ToUpper(strings.TrimSpace(r.Header.Get("CF-IPCountry")))
	if cc == "XX" || cc == "T1" {
		cc = ""
	}
	var lat, lon float64
	if rawLat := strings.TrimSpace(r.Header.Get("CF-IPLatitude")); rawLat != "" {
		if v, err := strconv.ParseFloat(rawLat, 64); err == nil {
			lat = v
		}
	}
	if rawLon := strings.TrimSpace(r.Header.Get("CF-IPLongitude")); rawLon != "" {
		if v, err := strconv.ParseFloat(rawLon, 64); err == nil {
			lon = v
		}
	}
	return trustedCFGeo{
		CountryCode: clampStr(cc, 8),
		Region:      clampStr(strings.TrimSpace(r.Header.Get("CF-IPRegion")), 80),
		City:        clampStr(strings.TrimSpace(r.Header.Get("CF-IPCity")), 100),
		Lat:         lat,
		Lon:         lon,
		Timezone:    clampStr(strings.TrimSpace(r.Header.Get("CF-Timezone")), 64),
	}
}

func mergeGeoForAnalytics(geo geoip.Info, cf trustedCFGeo) geoip.Info {
	if geo.CountryCode == "" && cf.CountryCode != "" {
		geo.CountryCode = cf.CountryCode
	}
	if geo.Region == "" && cf.Region != "" {
		geo.Region = cf.Region
	}
	if geo.City == "" && cf.City != "" {
		geo.City = cf.City
	}
	if geo.Lat == 0 && geo.Lon == 0 && (cf.Lat != 0 || cf.Lon != 0) {
		geo.Lat = cf.Lat
		geo.Lon = cf.Lon
	}
	if geo.Timezone == "" && cf.Timezone != "" {
		geo.Timezone = cf.Timezone
	}
	return geo
}

func buildVisitorHash(tsMs int64, clientIP, ua string) string {
	dayStr := time.UnixMilli(tsMs).UTC().Format("2006-01-02")
	sum := sha256.Sum256([]byte(dayStr + "|" + strings.TrimSpace(clientIP) + "|" + strings.TrimSpace(ua)))
	return hex.EncodeToString(sum[:8])
}

func (rt *Router) ensureAnalyticsCollectorLocked() bool {
	if rt.analyticsStopped {
		return false
	}
	if rt.analyticsStarted {
		return true
	}
	rt.analyticsStarted = true
	eventsCh := make(chan repo.AnalyticsEvent, 512)
	flushCh := make(chan chan struct{}, 8)
	stopCh := make(chan struct{})
	doneCh := make(chan struct{})
	rt.analyticsEventsCh = eventsCh
	rt.analyticsFlushCh = flushCh
	rt.analyticsStopCh = stopCh
	rt.analyticsDoneCh = doneCh

	go func() {
		defer close(doneCh)
		ticker := time.NewTicker(250 * time.Millisecond)
		defer ticker.Stop()
		batch := make([]repo.AnalyticsEvent, 0, 32)
		flush := func() {
			if len(batch) == 0 || rt.analytics == nil {
				batch = batch[:0]
				return
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			_ = rt.analytics.InsertBatch(ctx, batch)
			cancel()
			batch = batch[:0]
		}
		drainAndFlush := func() {
			for {
				select {
				case ev := <-eventsCh:
					batch = append(batch, ev)
				default:
					flush()
					return
				}
			}
		}
		for {
			select {
			case ev := <-eventsCh:
				batch = append(batch, ev)
				if len(batch) >= 32 {
					flush()
				}
			case <-ticker.C:
				flush()
			case done := <-flushCh:
				drainAndFlush()
				close(done)
			case <-stopCh:
				drainAndFlush()
				return
			}
		}
	}()
	return true
}

func (rt *Router) stopAnalyticsCollector(ctx context.Context) {
	if rt == nil {
		return
	}
	rt.analyticsMu.Lock()
	if rt.analyticsStopped {
		doneCh := rt.analyticsDoneCh
		rt.analyticsMu.Unlock()
		if doneCh != nil {
			select {
			case <-doneCh:
			case <-ctx.Done():
			}
		}
		return
	}
	rt.analyticsStopped = true
	started := rt.analyticsStarted
	stopCh := rt.analyticsStopCh
	doneCh := rt.analyticsDoneCh
	rt.analyticsMu.Unlock()

	if !started || stopCh == nil || doneCh == nil {
		return
	}
	close(stopCh)
	select {
	case <-doneCh:
	case <-ctx.Done():
	}
}

func (rt *Router) submitAnalyticsEvent(ev repo.AnalyticsEvent) {
	if rt == nil || rt.analytics == nil {
		return
	}
	rt.analyticsMu.Lock()
	ok := rt.ensureAnalyticsCollectorLocked()
	eventsCh := rt.analyticsEventsCh
	rt.analyticsMu.Unlock()
	if !ok || eventsCh == nil {
		return
	}
	select {
	case eventsCh <- ev:
	default:
	}
}

// FlushAnalytics forces buffered analytics events to be written to SQLite (used in tests and shutdown).
func (rt *Router) FlushAnalytics(ctx context.Context) {
	if rt == nil || rt.analytics == nil {
		return
	}
	if ctx == nil {
		ctx = context.Background()
	}
	rt.analyticsMu.Lock()
	started := rt.analyticsStarted && !rt.analyticsStopped
	flushCh := rt.analyticsFlushCh
	doneCh := rt.analyticsDoneCh
	rt.analyticsMu.Unlock()
	if !started || flushCh == nil {
		return
	}
	done := make(chan struct{})
	select {
	case flushCh <- done:
	case <-doneCh:
		return
	case <-ctx.Done():
		return
	}
	select {
	case <-done:
	case <-doneCh:
	case <-ctx.Done():
	}
}

func buildAnalyticsEventFromContext(
	tsMs int64,
	profileID, profileName, shareID, shareRemark, accessType, outcome, rejectReason string,
	httpStatus int,
	clientIP, clientUA, domain, targetFormat, refererHost, language string,
	geo geoip.Info,
	durationMs int64,
	nodeCount, sourceCount, successCount, failCount int,
) repo.AnalyticsEvent {
	parsedUA := subscription.ParseClientAnalytics(clientUA)
	countryCode := strings.ToUpper(strings.TrimSpace(geo.CountryCode))
	country := strings.TrimSpace(geo.Country)
	if country == "" {
		country = countryCode
	}
	isp := strings.TrimSpace(geo.ISP)
	if isp == "" {
		isp = strings.TrimSpace(geo.Org)
	}
	asn := strings.TrimPrefix(strings.ToUpper(strings.TrimSpace(geo.ASN)), "AS")

	return repo.AnalyticsEvent{
		ID:           randomUUID(),
		TsMs:         tsMs,
		ProfileID:    profileID,
		ProfileName:  profileName,
		ShareID:      shareID,
		ShareRemark:  shareRemark,
		AccessType:   accessType,
		Outcome:      outcome,
		RejectReason: rejectReason,
		HTTPStatus:   httpStatus,
		VisitorHash:  buildVisitorHash(tsMs, clientIP, clientUA),
		ClientIP:     clientIP,
		CountryCode:  countryCode,
		Country:      country,
		Region:       strings.TrimSpace(geo.Region),
		City:         geoip.FormatCityDisplay(geo),
		Lat:          geo.Lat,
		Lon:          geo.Lon,
		Timezone:     strings.TrimSpace(geo.Timezone),
		ISP:          isp,
		ASN:          asn,
		ClientKind:   parsedUA.ClientKind,
		ClientName:   parsedUA.ClientName,
		Browser:      parsedUA.Browser,
		BrowserType:  parsedUA.BrowserType,
		OS:           parsedUA.OS,
		Device:       parsedUA.Device,
		DeviceType:   parsedUA.DeviceType,
		RefererHost:  refererHost,
		Language:     language,
		TargetFormat: targetFormat,
		UserAgent:    clientUA,
		Domain:       domain,
		DurationMs:   durationMs,
		NodeCount:    nodeCount,
		SourceCount:  sourceCount,
		SuccessCount: successCount,
		FailCount:    failCount,
	}
}
