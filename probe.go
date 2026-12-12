package main

import (
	"context"
	"errors"
	"html"
	"io"
	"net"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
)

/* NILE SAVE: صفحة المتصفح بتقرأ صفحة خارجية على السيرفر وترجّع روابط
   الفيديو والصوت اللي فيها. التحميل نفسه بيحصل في المتصفح. */

// downloaderCSP بيتبع على كل مسارات /downloader/ — التطبيق كله ملفات محلية
// وبيوصل للشبكة بالـ fetch بس، فمش محتاج أي سكربت أو ستايل من برّه.
const downloaderCSP = "script-src 'self'; style-src 'self'; object-src 'none'; base-uri 'none'; connect-src *; media-src 'self' blob:"

const probeMaxBody = 4 << 20 // 4 ميجا من الـ HTML

var (
	reVideoSrc   = regexp.MustCompile(`(?i)<video[^>]*\ssrc\s*=\s*["']([^"']+)["']`)
	reSourceSrc  = regexp.MustCompile(`(?i)<source[^>]*\ssrc\s*=\s*["']([^"']+)["']`)
	reAudioSrc   = regexp.MustCompile(`(?i)<audio[^>]*\ssrc\s*=\s*["']([^"']+)["']`)
	reMetaMedia  = regexp.MustCompile(`(?i)<meta[^>]*(?:property|name|itemprop)\s*=\s*["'](?:og:video(?::secure_url|:url)?|og:audio(?::secure_url|:url)?|twitter:player:stream|contenturl)["'][^>]*content\s*=\s*["']([^"']+)["']`)
	reMetaMedia2 = regexp.MustCompile(`(?i)<meta[^>]*content\s*=\s*["']([^"']+)["'][^>]*(?:property|name|itemprop)\s*=\s*["'](?:og:video(?::secure_url|:url)?|og:audio(?::secure_url|:url)?|twitter:player:stream|contenturl)["']`)
	reAbsMedia   = regexp.MustCompile(`(?i)https?://[^\s"'<>\\]+?\.(?:mp4|webm|m4v|mov|mkv|m3u8|mp3|m4a|aac|ogg|wav|flac)(?:\?[^\s"'<>\\]*)?`)
	reTitle      = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)
	reSpaces     = regexp.MustCompile(`\s+`)
)

type probeItem struct {
	URL   string `json:"url"`
	Kind  string `json:"kind"`
	Name  string `json:"name"`
	Label string `json:"label"`
}

func mediaKind(u string) string {
	low := strings.ToLower(u)
	if i := strings.IndexAny(low, "?#"); i >= 0 {
		low = low[:i]
	}
	switch {
	case strings.HasSuffix(low, ".m3u8"):
		return "hls"
	case strings.HasSuffix(low, ".mp3"), strings.HasSuffix(low, ".m4a"),
		strings.HasSuffix(low, ".aac"), strings.HasSuffix(low, ".ogg"),
		strings.HasSuffix(low, ".wav"), strings.HasSuffix(low, ".flac"):
		return "audio"
	default:
		return "video"
	}
}

func mediaName(u string) string {
	pu, err := url.Parse(u)
	if err != nil {
		return "media"
	}
	n := path.Base(pu.Path)
	if n == "" || n == "." || n == "/" {
		n = "media"
	}
	if unescaped, err := url.PathUnescape(n); err == nil {
		n = unescaped
	}
	n = strings.Map(func(r rune) rune {
		switch r {
		case '\\', '/', ':', '*', '?', '"', '<', '>', '|':
			return '_'
		}
		return r
	}, n)
	if len(n) > 110 {
		n = n[:110]
	}
	return n
}

func shortLabel(u string) string {
	pu, err := url.Parse(u)
	if err != nil {
		return u
	}
	host := strings.TrimPrefix(pu.Host, "www.")
	s := host + pu.Path
	if len(s) > 90 {
		s = s[:90] + "…"
	}
	return s
}

// unescapeTitle بيحوّل عناوين زي &lt;video&gt; لعنوان مقروء عادي.
func unescapeTitle(raw string) string {
	t := html.UnescapeString(strings.TrimSpace(reSpaces.ReplaceAllString(raw, " ")))
	if len([]rune(t)) > 90 {
		t = string([]rune(t)[:90])
	}
	return t
}

func isMediaContentType(ct string) bool {
	ct = strings.ToLower(ct)
	for _, p := range []string{"video/", "audio/", "application/vnd.apple.mpegurl", "application/x-mpegurl", "application/mpegurl", "application/ogg", "binary/octet-stream"} {
		if strings.HasPrefix(ct, p) {
			return true
		}
	}
	return false
}

func publicHost(host string) bool {
	if host == "" {
		return false
	}
	if ip := net.ParseIP(host); ip != nil {
		return publicIP(ip)
	}
	ips, err := net.LookupIP(host)
	if err != nil || len(ips) == 0 {
		return false
	}
	for _, ip := range ips {
		if !publicIP(ip) {
			return false
		}
	}
	return true
}

func publicIP(ip net.IP) bool {
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsUnspecified() ||
		ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() {
		return false
	}
	if ip4 := ip.To4(); ip4 != nil {
		switch {
		case ip4[0] == 0: // 0.0.0.0/8
			return false
		case ip4[0] == 100 && ip4[1] >= 64 && ip4[1] <= 127: // 100.64.0.0/10 (CGNAT)
			return false
		case ip4[0] == 192 && ip4[1] == 0 && ip4[2] == 0: // 192.0.0.0/24
			return false
		case ip4[0] == 198 && (ip4[1] == 18 || ip4[1] == 19): // 198.18.0.0/15
			return false
		}
	}
	return true
}

var errBlockedAddr = errors.New("probe: address not allowed")

// publicDialControl بيراجع العنوان الفعلي اللي بيتصل بيه Socket، مش الاسم بس.
func publicDialControl(network, address string, _ syscall.RawConn) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return errBlockedAddr
	}
	ip := net.ParseIP(host)
	if ip == nil || !publicIP(ip) {
		return errBlockedAddr
	}
	return nil
}

// probeTransport بيتصل بنفسه بدل الـ transport الافتراضي، وبيراجع الـ IP
// وقت الاتصال نفسه (Control) عشان اسم دومين يغيّر عنوانه بعد الفحص
// (DNS rebinding) ما يوصلش لعنوان داخلي.
var probeTransport = &http.Transport{
	Proxy: nil,
	DialContext: (&net.Dialer{
		Timeout:   10 * time.Second,
		KeepAlive: 30 * time.Second,
		Control:   publicDialControl,
	}).DialContext,
	TLSHandshakeTimeout:   10 * time.Second,
	ResponseHeaderTimeout: 15 * time.Second,
	MaxIdleConns:          16,
	IdleConnTimeout:       30 * time.Second,
	ForceAttemptHTTP2:     true,
}

// probeKey بيرجّع مفتاح الحد لكل عميل. X-Forwarded-For ممكن يتزوّر،
// عشان كده في حد عام (probeGlobal) وراه كضمان.
func probeKey(r *http.Request) string {
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		first := strings.TrimSpace(strings.Split(xff, ",")[0])
		if ip := net.ParseIP(first); ip != nil {
			return ip.String()
		}
	}
	if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		return host
	}
	return r.RemoteAddr
}

var probeCount atomic.Uint64

func (a *app) handleProbe(w http.ResponseWriter, r *http.Request) {
	raw := strings.TrimSpace(r.URL.Query().Get("url"))
	if raw == "" {
		fail(w, http.StatusBadRequest, "حطّ رابط الصفحة")
		return
	}
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	target, err := url.Parse(raw)
	if err != nil || target.Host == "" || (target.Scheme != "http" && target.Scheme != "https") {
		fail(w, http.StatusBadRequest, "الرابط مش صحيح")
		return
	}
	if !publicHost(target.Hostname()) {
		fail(w, http.StatusBadRequest, "الرابط ده مش مسموح")
		return
	}

	// حد لكل عميل + حد عام، وعدد محدود من الطلبات الخارجية في نفس الوقت.
	key := probeKey(r)
	if !a.probeRL.allow(key) || !a.probeGlobal.allow("all") {
		w.Header().Set("Retry-After", "60")
		fail(w, http.StatusTooManyRequests, "طلبات كتير على المتصفح، استنى شوية وجرّب تاني")
		return
	}
	a.probeRL.fail(key)
	a.probeGlobal.fail("all")
	if probeCount.Add(1)%512 == 0 {
		a.probeRL.sweep()
	}

	select {
	case a.probeSem <- struct{}{}:
		defer func() { <-a.probeSem }()
	default:
		fail(w, http.StatusServiceUnavailable, "المتصفح مشغول دلوقتي، جرّب بعد لحظة")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 18*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
	if err != nil {
		fail(w, http.StatusBadRequest, "الرابط مش صحيح")
		return
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Linux; Android 14; Pixel 7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0.0.0 Mobile Safari/537.36")
	req.Header.Set("Accept", "text/html,application/xhtml+xml,video/*,audio/*;q=0.9,*/*;q=0.8")
	req.Header.Set("Accept-Language", "ar,en;q=0.8")

	client := &http.Client{
		Transport: probeTransport,
		Timeout:   18 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return http.ErrUseLastResponse
			}
			if !publicHost(req.URL.Hostname()) {
				return http.ErrUseLastResponse
			}
			return nil
		},
	}

	res, err := client.Do(req)
	if err != nil {
		fail(w, http.StatusBadGateway, "مش قادر أوصل للصفحة دي")
		return
	}
	defer res.Body.Close()

	finalURL := res.Request.URL.String()
	ct := res.Header.Get("Content-Type")

	// الرابط نفسه ملف ميديا
	if isMediaContentType(ct) && !strings.Contains(strings.ToLower(ct), "text/html") {
		kind := mediaKind(finalURL)
		writeJSON(w, http.StatusOK, map[string]any{
			"title": mediaName(finalURL),
			"page":  finalURL,
			"items": []probeItem{{URL: finalURL, Kind: kind, Name: mediaName(finalURL), Label: shortLabel(finalURL)}},
		})
		return
	}

	body, err := io.ReadAll(io.LimitReader(res.Body, probeMaxBody))
	if err != nil {
		fail(w, http.StatusBadGateway, "مقدرتش أقرا الصفحة")
		return
	}

	page := strings.ReplaceAll(string(body), `\/`, `/`)
	title := ""
	if m := reTitle.FindStringSubmatch(page); len(m) > 1 {
		title = unescapeTitle(m[1])
	}

	seen := map[string]bool{}
	items := make([]probeItem, 0, 12)

	add := func(candidate string) {
		candidate = strings.TrimSpace(candidate)
		if candidate == "" || strings.HasPrefix(candidate, "data:") ||
			strings.HasPrefix(candidate, "blob:") || strings.HasPrefix(candidate, "javascript:") {
			return
		}
		abs, err := url.Parse(candidate)
		if err != nil {
			return
		}
		if !abs.IsAbs() {
			base, err := url.Parse(finalURL)
			if err != nil {
				return
			}
			abs = base.ResolveReference(abs)
		}
		if abs.Scheme != "http" && abs.Scheme != "https" {
			return
		}
		// عنوان IP مكتوب صريح وجوّه الشبكة الداخلية ما ينفعش يظهر في القائمة
		if ip := net.ParseIP(abs.Hostname()); ip != nil && !publicIP(ip) {
			return
		}
		full := abs.String()
		if seen[full] {
			return
		}
		seen[full] = true
		items = append(items, probeItem{
			URL:   full,
			Kind:  mediaKind(full),
			Name:  mediaName(full),
			Label: shortLabel(full),
		})
	}

	for _, re := range []*regexp.Regexp{reVideoSrc, reSourceSrc, reAudioSrc, reMetaMedia, reMetaMedia2} {
		for _, m := range re.FindAllStringSubmatch(page, -1) {
			if len(m) > 1 {
				add(m[1])
			}
		}
	}
	for _, m := range reAbsMedia.FindAllString(page, -1) {
		add(m)
	}

	if len(items) > 40 {
		items = items[:40]
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"title": title,
		"page":  finalURL,
		"items": items,
	})
}
