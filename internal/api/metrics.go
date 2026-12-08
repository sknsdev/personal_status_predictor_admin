// Парсер экспозиции Prometheus: вытаскивает psp_*-метрики бэкенда
// в структуры, удобные для таблиц админки.
package api

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

var sampleRe = regexp.MustCompile(`^([a-zA-Z_:][a-zA-Z0-9_:]*)(?:\{([^}]*)\})?\s+([0-9.eE+-]+)`)

// RouteStat — HTTP-активность одного маршрута.
type RouteStat struct {
	Route  string
	Count  int64 // всего запросов
	AvgSec float64
}

// SourceStat — походы к внешнему источнику.
type SourceStat struct {
	Name  string
	OK    int64
	Error int64
}

// CacheStat — попадания/промахи кэша.
type CacheStat struct {
	Name string
	Hit  int64
	Miss int64
}

// DigestStat — доставки утреннего дайджеста по результату.
type DigestStat struct {
	Result string
	Count  int64
}

// Metrics — дашборд-сводка /metrics.
type Metrics struct {
	Routes        []RouteStat
	Sources       []SourceStat
	Caches        []CacheStat
	Digest        []DigestStat
	SnapshotPass  float64 // секунд, последний проход
	SnapshotUsers float64 // записано пользователей за последний проход
}

// ParseMetrics — разбор текста экспозиции.
func ParseMetrics(text string) *Metrics {
	m := &Metrics{}
	routeCount := map[string]int64{}
	routeSum := map[string]float64{}
	routeN := map[string]int64{}
	srcOK := map[string]int64{}
	srcErr := map[string]int64{}
	cacheHit := map[string]int64{}
	cacheMiss := map[string]int64{}
	digest := map[string]int64{}

	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		mm := sampleRe.FindStringSubmatch(line)
		if mm == nil {
			continue
		}
		name, labels, valStr := mm[1], mm[2], mm[3]
		val, err := strconv.ParseFloat(valStr, 64)
		if err != nil {
			continue
		}
		lbl := parseLabels(labels)
		switch name {
		case "psp_http_requests_total":
			r := lbl["route"]
			routeCount[r] += int64(val)
		case "psp_http_duration_seconds_sum":
			routeSum[lbl["route"]] += val
		case "psp_http_duration_seconds_count":
			routeN[lbl["route"]] += int64(val)
		case "psp_source_fetches_total":
			if lbl["result"] == "error" {
				srcErr[lbl["source"]] += int64(val)
			} else {
				srcOK[lbl["source"]] += int64(val)
			}
		case "psp_cache_lookups_total":
			if lbl["result"] == "hit" {
				cacheHit[lbl["cache"]] += int64(val)
			} else {
				cacheMiss[lbl["cache"]] += int64(val)
			}
		case "psp_snapshot_last_pass_seconds":
			m.SnapshotPass = val
		case "psp_snapshot_users_last_pass":
			m.SnapshotUsers = val
		case "psp_digest_sent_total":
			digest[lbl["result"]] += int64(val)
		}
	}

	names := make([]string, 0, len(routeCount))
	for r := range routeCount {
		names = append(names, r)
	}
	sort.Slice(names, func(i, j int) bool { return routeCount[names[i]] > routeCount[names[j]] })
	for _, r := range names {
		rs := RouteStat{Route: r, Count: routeCount[r]}
		if n := routeN[r]; n > 0 {
			rs.AvgSec = routeSum[r] / float64(n)
		}
		m.Routes = append(m.Routes, rs)
	}

	srcs := make([]string, 0, len(srcOK)+len(srcErr))
	seen := map[string]bool{}
	for s := range srcOK {
		srcs = append(srcs, s)
		seen[s] = true
	}
	for s := range srcErr {
		if !seen[s] {
			srcs = append(srcs, s)
		}
	}
	sort.Strings(srcs)
	for _, s := range srcs {
		m.Sources = append(m.Sources, SourceStat{Name: s, OK: srcOK[s], Error: srcErr[s]})
	}

	cs := make([]string, 0, len(cacheHit)+len(cacheMiss))
	seen = map[string]bool{}
	for c := range cacheHit {
		cs = append(cs, c)
		seen[c] = true
	}
	for c := range cacheMiss {
		if !seen[c] {
			cs = append(cs, c)
		}
	}
	sort.Strings(cs)
	for _, c := range cs {
		m.Caches = append(m.Caches, CacheStat{Name: c, Hit: cacheHit[c], Miss: cacheMiss[c]})
	}

	for r, n := range digest {
		m.Digest = append(m.Digest, DigestStat{Result: r, Count: n})
	}
	sort.Slice(m.Digest, func(i, j int) bool { return m.Digest[i].Count > m.Digest[j].Count })
	return m
}

// parseLabels — "a=\"1\",b=\"2\"" → map; значения в кавычках.
func parseLabels(s string) map[string]string {
	out := map[string]string{}
	if s == "" {
		return out
	}
	for _, pair := range strings.Split(s, ",") {
		k, v, ok := strings.Cut(pair, "=")
		if !ok {
			continue
		}
		out[strings.TrimSpace(k)] = strings.Trim(strings.TrimSpace(v), `"`)
	}
	return out
}

// HitRate — доля попаданий в процентах (для шаблона).
func (c CacheStat) HitRate() float64 {
	t := c.Hit + c.Miss
	if t == 0 {
		return 0
	}
	return float64(c.Hit) / float64(t) * 100
}

// FormatSeconds — «1.52 с» / «4 мс».
func FormatSeconds(sec float64) string {
	if sec < 0 {
		return "—"
	}
	if sec < 0.1 {
		return fmt.Sprintf("%.0f мс", sec*1000)
	}
	return fmt.Sprintf("%.2f с", sec)
}
