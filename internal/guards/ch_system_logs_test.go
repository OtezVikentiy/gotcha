package guards

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

type chLogSection struct {
	ttl    string
	engine string
	remove bool
}

// Прямые дети корневого <clickhouse>: имя секции → тексты её <ttl>/<engine> и атрибут remove.
func parseCHLogSections(t *testing.T, path string) map[string]chLogSection {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	sections := map[string]chLogSection{}
	dec := xml.NewDecoder(bytes.NewReader(raw))
	depth := 0
	current := ""
	inTTL, inEngine := false, false
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatalf("разбор %s: %v", path, err)
		}
		switch el := tok.(type) {
		case xml.StartElement:
			depth++
			switch {
			case depth == 2:
				current = el.Name.Local
				sec := chLogSection{}
				for _, a := range el.Attr {
					if a.Name.Local == "remove" && a.Value == "1" {
						sec.remove = true
					}
				}
				sections[current] = sec
			case depth == 3 && current != "":
				switch el.Name.Local {
				case "ttl":
					inTTL = true
				case "engine":
					inEngine = true
				}
			}
		case xml.EndElement:
			switch depth {
			case 3:
				inTTL, inEngine = false, false
			case 2:
				current = ""
			}
			depth--
		case xml.CharData:
			if (inTTL || inEngine) && current != "" {
				sec := sections[current]
				if inTTL {
					sec.ttl += string(el)
				}
				if inEngine {
					sec.engine += string(el)
				}
				sections[current] = sec
			}
		}
	}
	for name, sec := range sections {
		sec.ttl = strings.TrimSpace(sec.ttl)
		sec.engine = strings.TrimSpace(sec.engine)
		sections[name] = sec
	}
	return sections
}

var canonicalCHTTLRe = regexp.MustCompile(`^event_date \+ INTERVAL [0-9]+ DAY DELETE$`)

// Список стоковых логов зафиксирован под pinned-образ clickhouse-server:25.3-alpine;
// при bump образа пересматривается сознательно — новый лог не проскочит без TTL.
func TestCHSystemLogsDefaultTTL(t *testing.T) {
	root, err := findRoot()
	if err != nil {
		t.Fatal(err)
	}
	common := parseCHLogSections(t, filepath.Join(root, "deploy", "clickhouse", "00-common.xml"))
	small := parseCHLogSections(t, filepath.Join(root, "deploy", "clickhouse", "10-small.xml"))

	stockLogs := []string{
		"asynchronous_insert_log", "asynchronous_metric_log", "backup_log",
		"blob_storage_log", "crash_log", "error_log", "latency_log",
		"metric_log", "opentelemetry_span_log", "part_log",
		"processors_profile_log", "query_log", "query_metric_log",
		"query_thread_log", "query_views_log", "text_log", "trace_log",
	}
	wantTTL := map[string]int{
		"asynchronous_insert_log": 3, "asynchronous_metric_log": 3,
		"backup_log": 3, "blob_storage_log": 30,
		"error_log": 7, "latency_log": 3,
		"metric_log": 7, "part_log": 3,
		"processors_profile_log": 3, "query_log": 7,
		"query_metric_log": 3, "query_thread_log": 3,
		"query_views_log": 3, "text_log": 3, "trace_log": 3,
	}

	t.Run("common-ttl", func(t *testing.T) {
		if _, ok := common["crash_log"]; ok {
			t.Error("в 00-common.xml есть секция crash_log — следы падений должны переживать " +
				"инцидент, TTL им не ставим")
		}
		for name, days := range wantTTL {
			sec, ok := common[name]
			if !ok {
				t.Errorf("нет секции %s с TTL %d дн.", name, days)
				continue
			}
			want := fmt.Sprintf("event_date + INTERVAL %d DAY DELETE", days)
			if sec.ttl != want {
				t.Errorf("%s: <ttl> = %q, ожидалось %q — без него лог растёт бесконечно",
					name, sec.ttl, want)
			}
		}
		span, ok := common["opentelemetry_span_log"]
		if !ok {
			t.Error("нет секции opentelemetry_span_log — без неё лог остаётся включённым без TTL")
		} else {
			if span.ttl != "" {
				t.Errorf("opentelemetry_span_log: отдельный <ttl> = %q — у системной таблицы "+
					"с явным engine CH отклоняет его (BAD_ARGUMENTS), сервер не стартует", span.ttl)
			}
			if span.engine == "" {
				t.Error("opentelemetry_span_log: нет <engine> — единственного места, " +
					"где CH принимает TTL этой таблицы")
			} else if !strings.Contains(span.engine, "TTL finish_date + toIntervalDay(3)") {
				t.Errorf("opentelemetry_span_log: <engine> = %q, не содержит "+
					"«TTL finish_date + toIntervalDay(3)»", span.engine)
			}
		}
	})

	t.Run("common-no-extra", func(t *testing.T) {
		stock := map[string]bool{}
		for _, n := range stockLogs {
			stock[n] = true
		}
		for name := range common {
			if !stock[name] {
				t.Errorf("неожиданная секция %s (нет в стоковом списке 25.3) — секция в "+
					"config.d ВКЛЮЧИЛА бы лог, выключенный в стоке", name)
			}
		}
	})

	t.Run("small-removes", func(t *testing.T) {
		for _, name := range []string{
			"asynchronous_metric_log", "trace_log", "text_log", "latency_log",
			"processors_profile_log", "error_log", "part_log",
			"query_thread_log", "query_views_log",
		} {
			sec, ok := small[name]
			if !ok || !sec.remove {
				t.Errorf("в 10-small.xml нет <%s remove=\"1\"/> — на стеснённом железе "+
					"этот лог даёт львиную долю вставок и мерж-амплификацию", name)
			}
		}
		sec, ok := small["metric_log"]
		if !ok {
			t.Fatal("в 10-small.xml нет секции metric_log — единственного лога, " +
				"оставленного профилем small")
		}
		if !canonicalCHTTLRe.MatchString(sec.ttl) {
			t.Errorf("10-small.xml: <ttl> metric_log = %q, не матчит канонический формат "+
				"event_date + INTERVAL N DAY DELETE", sec.ttl)
		}
	})
}
