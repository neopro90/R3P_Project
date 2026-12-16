package main

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"go.etcd.io/bbolt"
)

//go:embed ai_knowledge_seed.json
var embeddedKnowledgeSeedJSON []byte

type KnowledgeEntry struct {
	ID       string   `json:"id"`
	Category string   `json:"category"`
	Title    string   `json:"title"`
	Path     string   `json:"path,omitempty"`
	Tags     []string `json:"tags,omitempty"`
	Summary  string   `json:"summary"`
	Details  string   `json:"details"`
}

type KnowledgeBundle struct {
	SchemaVersion  int              `json:"schema_version"`
	ProjectVersion string           `json:"project_version"`
	ContentHash    string           `json:"content_hash"`
	EntryCount     int              `json:"entry_count"`
	Entries        []KnowledgeEntry `json:"entries"`
}

type KnowledgeSearchHit struct {
	Entry KnowledgeEntry `json:"entry"`
	Score int            `json:"score"`
}

var (
	aiKnowledgeMu     sync.RWMutex
	aiKnowledgeLoaded bool
	aiKnowledgeBundle KnowledgeBundle
	aiKnowledgeSynced bool
)

var vietnameseRuneFold = map[rune]rune{
	'à': 'a', 'á': 'a', 'ạ': 'a', 'ả': 'a', 'ã': 'a',
	'â': 'a', 'ầ': 'a', 'ấ': 'a', 'ậ': 'a', 'ẩ': 'a', 'ẫ': 'a',
	'ă': 'a', 'ằ': 'a', 'ắ': 'a', 'ặ': 'a', 'ẳ': 'a', 'ẵ': 'a',
	'è': 'e', 'é': 'e', 'ẹ': 'e', 'ẻ': 'e', 'ẽ': 'e',
	'ê': 'e', 'ề': 'e', 'ế': 'e', 'ệ': 'e', 'ể': 'e', 'ễ': 'e',
	'ì': 'i', 'í': 'i', 'ị': 'i', 'ỉ': 'i', 'ĩ': 'i',
	'ò': 'o', 'ó': 'o', 'ọ': 'o', 'ỏ': 'o', 'õ': 'o',
	'ô': 'o', 'ồ': 'o', 'ố': 'o', 'ộ': 'o', 'ổ': 'o', 'ỗ': 'o',
	'ơ': 'o', 'ờ': 'o', 'ớ': 'o', 'ợ': 'o', 'ở': 'o', 'ỡ': 'o',
	'ù': 'u', 'ú': 'u', 'ụ': 'u', 'ủ': 'u', 'ũ': 'u',
	'ư': 'u', 'ừ': 'u', 'ứ': 'u', 'ự': 'u', 'ử': 'u', 'ữ': 'u',
	'ỳ': 'y', 'ý': 'y', 'ỵ': 'y', 'ỷ': 'y', 'ỹ': 'y',
	'đ': 'd',
}

// foldVietnameseText lowercases and strips Vietnamese diacritics for fuzzy matching.
func foldVietnameseText(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range strings.ToLower(s) {
		if repl, ok := vietnameseRuneFold[r]; ok {
			b.WriteRune(repl)
			continue
		}
		if unicode.Is(unicode.Mn, r) {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func tokenizeSearchQuery(q string) []string {
	folded := foldVietnameseText(strings.TrimSpace(q))
	if folded == "" {
		return nil
	}
	raw := strings.FieldsFunc(folded, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_' && r != '.' && r != '/' && r != '-'
	})
	seen := map[string]struct{}{}
	var out []string
	for _, tok := range raw {
		tok = strings.Trim(tok, "._/-")
		if len(tok) < 2 {
			continue
		}
		if _, dup := seen[tok]; dup {
			continue
		}
		seen[tok] = struct{}{}
		out = append(out, tok)
	}
	return out
}

func ensureAIKnowledgeLoaded() KnowledgeBundle {
	aiKnowledgeMu.RLock()
	if aiKnowledgeLoaded {
		b := aiKnowledgeBundle
		aiKnowledgeMu.RUnlock()
		return b
	}
	aiKnowledgeMu.RUnlock()

	return initAIKnowledgeBase()
}

// initAIKnowledgeBase loads the embedded R3P source knowledge bundle and syncs it
// into the bbolt knowledge_base bucket only when the content hash has changed.
func initAIKnowledgeBase() KnowledgeBundle {
	var parsed KnowledgeBundle
	if err := json.Unmarshal(embeddedKnowledgeSeedJSON, &parsed); err != nil {
		parsed = KnowledgeBundle{SchemaVersion: 1}
	}
	parsed.EntryCount = len(parsed.Entries)

	synced := syncKnowledgeBundleToBbolt(parsed)

	aiKnowledgeMu.Lock()
	aiKnowledgeBundle = parsed
	aiKnowledgeLoaded = true
	aiKnowledgeSynced = synced
	aiKnowledgeMu.Unlock()
	return parsed
}

func syncKnowledgeBundleToBbolt(bundle KnowledgeBundle) bool {
	if len(bundle.Entries) == 0 {
		return false
	}
	settingsDBMu.RLock()
	db := settingsDB
	settingsDBMu.RUnlock()
	if db == nil {
		return false
	}

	// Skip NAND write if bbolt already holds this exact hash.
	existingHash, ok := settingsDBGetRaw(bucketSystemMeta, "kb_hash")
	if ok && strings.TrimSpace(string(existingHash)) == bundle.ContentHash && bundle.ContentHash != "" {
		return true
	}

	err := db.Update(func(tx *bbolt.Tx) error {
		bkt, err := tx.CreateBucketIfNotExists([]byte(bucketKnowledgeBase))
		if err != nil {
			return err
		}
		validIDs := make(map[string]struct{}, len(bundle.Entries))
		for _, e := range bundle.Entries {
			if strings.TrimSpace(e.ID) == "" {
				continue
			}
			validIDs[e.ID] = struct{}{}
			raw, mErr := json.Marshal(e)
			if mErr != nil {
				continue
			}
			if pErr := bkt.Put([]byte(e.ID), raw); pErr != nil {
				return pErr
			}
		}
		// Prune stale built-in keys removed in newer releases (keep user custom-* entries).
		var toDelete [][]byte
		_ = bkt.ForEach(func(k, _ []byte) error {
			ks := string(k)
			if strings.HasPrefix(ks, "custom-") {
				return nil
			}
			if _, keep := validIDs[ks]; !keep {
				toDelete = append(toDelete, append([]byte(nil), k...))
			}
			return nil
		})
		for _, k := range toDelete {
			_ = bkt.Delete(k)
		}

		meta, err := tx.CreateBucketIfNotExists([]byte(bucketSystemMeta))
		if err != nil {
			return err
		}
		_ = meta.Put([]byte("kb_hash"), []byte(bundle.ContentHash))
		_ = meta.Put([]byte("kb_count"), []byte(strconv.Itoa(len(bundle.Entries))))
		_ = meta.Put([]byte("kb_version"), []byte(bundle.ProjectVersion))
		_ = meta.Put([]byte("kb_synced_at"), []byte(time.Now().UTC().Format(time.RFC3339)))
		return nil
	})
	return err == nil
}

func loadAllKnowledgeEntries() []KnowledgeEntry {
	bundle := ensureAIKnowledgeLoaded()
	entries := append([]KnowledgeEntry(nil), bundle.Entries...)

	// Merge any custom-* knowledge entries persisted in bbolt.
	settingsDBMu.RLock()
	db := settingsDB
	settingsDBMu.RUnlock()
	if db != nil {
		_ = db.View(func(tx *bbolt.Tx) error {
			bkt := tx.Bucket([]byte(bucketKnowledgeBase))
			if bkt == nil {
				return nil
			}
			return bkt.ForEach(func(k, v []byte) error {
				if !strings.HasPrefix(string(k), "custom-") {
					return nil
				}
				var e KnowledgeEntry
				if json.Unmarshal(v, &e) == nil && e.ID != "" {
					entries = append(entries, e)
				}
				return nil
			})
		})
	}
	return entries
}

func searchKnowledgeBase(query, category string, limit int) []KnowledgeSearchHit {
	if limit <= 0 {
		limit = 5
	}
	if limit > 12 {
		limit = 12
	}
	catFilter := strings.ToLower(strings.TrimSpace(category))
	qFolded := foldVietnameseText(strings.TrimSpace(query))
	tokens := tokenizeSearchQuery(query)
	entries := loadAllKnowledgeEntries()

	var hits []KnowledgeSearchHit
	isOverview := qFolded == "" || qFolded == "overview" || qFolded == "all" || qFolded == "tong quan"

	for _, e := range entries {
		if catFilter != "" && catFilter != "all" && strings.ToLower(e.Category) != catFilter {
			continue
		}
		if isOverview {
			score := 1
			if e.Category == "architecture" || e.Category == "storage_db" || e.Category == "hardware" {
				score = 10
			}
			hits = append(hits, KnowledgeSearchHit{Entry: e, Score: score})
			continue
		}

		idFold := foldVietnameseText(e.ID)
		titleFold := foldVietnameseText(e.Title)
		pathFold := foldVietnameseText(e.Path)
		catFold := foldVietnameseText(e.Category)
		summaryFold := foldVietnameseText(e.Summary)
		detailsFold := foldVietnameseText(e.Details)

		score := 0
		if qFolded == idFold || (pathFold != "" && strings.Contains(pathFold, qFolded)) {
			score += 40
		}
		if strings.Contains(titleFold, qFolded) {
			score += 25
		}
		for _, tok := range tokens {
			if tok == idFold || strings.Contains(idFold, tok) {
				score += 14
			}
			if strings.Contains(titleFold, tok) {
				score += 16
			}
			if strings.Contains(pathFold, tok) {
				score += 14
			}
			if tok == catFold {
				score += 10
			}
			for _, tag := range e.Tags {
				tf := foldVietnameseText(tag)
				if tf == tok {
					score += 15
					break
				}
				if strings.Contains(tf, tok) {
					score += 7
					break
				}
			}
			if strings.Contains(summaryFold, tok) {
				score += 8
			}
			if strings.Contains(detailsFold, tok) {
				score += 3
			}
		}
		if score > 0 {
			hits = append(hits, KnowledgeSearchHit{Entry: e, Score: score})
		}
	}

	sort.Slice(hits, func(i, j int) bool {
		if hits[i].Score != hits[j].Score {
			return hits[i].Score > hits[j].Score
		}
		return hits[i].Entry.ID < hits[j].Entry.ID
	})
	if len(hits) > limit {
		hits = hits[:limit]
	}
	return hits
}

func formatKnowledgeSearchForTool(query, category string, limit int) string {
	bundle := ensureAIKnowledgeLoaded()
	hits := searchKnowledgeBase(query, category, limit)
	if len(hits) == 0 {
		return fmt.Sprintf("Kho tri thức R3P (%d mục, hash %s): không tìm thấy kết quả khớp với %q.", bundle.EntryCount, bundle.ContentHash, query)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Kho tri thức R3P (%d/%d mục phù hợp, version=%s):\n", len(hits), bundle.EntryCount, bundle.ProjectVersion)
	for i, h := range hits {
		e := h.Entry
		fmt.Fprintf(&b, "\n[%d] %s (%s | %s)\n", i+1, e.Title, e.Category, e.Path)
		fmt.Fprintf(&b, "Tóm tắt: %s\n", e.Summary)
		if details := strings.TrimSpace(e.Details); details != "" {
			if len(details) > 950 {
				details = details[:950] + "\n...(trimmed)"
			}
			fmt.Fprintf(&b, "Chi tiết:\n%s\n", details)
		}
	}
	return strings.TrimSpace(b.String())
}

func knowledgeBaseCategoriesSummary() map[string]int {
	entries := loadAllKnowledgeEntries()
	counts := map[string]int{}
	for _, e := range entries {
		counts[e.Category]++
	}
	return counts
}

// GET /api/v1/ai/knowledge?q=...&category=...&limit=...
func handleAIKnowledge(w http.ResponseWriter, r *http.Request) {
	if !requireOpenWrt(w) {
		return
	}
	if r.Method != http.MethodGet {
		writeJSON(w, http.StatusMethodNotAllowed, false, "method not allowed")
		return
	}
	bundle := ensureAIKnowledgeLoaded()
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	cat := strings.TrimSpace(r.URL.Query().Get("category"))
	limit, _ := strconv.Atoi(strings.TrimSpace(r.URL.Query().Get("limit")))
	if limit <= 0 {
		limit = 8
	}
	if r.URL.Query().Get("all") == "1" {
		limit = len(bundle.Entries) + 50
	}

	hits := searchKnowledgeBase(q, cat, limit)
	aiKnowledgeMu.RLock()
	synced := aiKnowledgeSynced
	aiKnowledgeMu.RUnlock()

	writeJSON(w, http.StatusOK, true, map[string]interface{}{
		"schema_version":  bundle.SchemaVersion,
		"project_version": bundle.ProjectVersion,
		"content_hash":    bundle.ContentHash,
		"entry_count":     bundle.EntryCount,
		"synced_to_bbolt": synced,
		"categories":      knowledgeBaseCategoriesSummary(),
		"query":           q,
		"category":        cat,
		"hits":            hits,
	})
}
