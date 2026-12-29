//go:build linux || windows

package clipboardshelf

import (
	"os"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/0disoft/krasis/internal/securefs"
)

type searchEntry struct {
	bytes             int
	summary           Summary
	titleKey, textKey string
	originalText      string
}

type shelfSearchCache struct {
	base    string
	file    os.FileInfo
	entries []searchEntry
}

// Protected by gate. Keep at most one validated shelf and never retain PNGs.
var searchCache shelfSearchCache

type SearchResult struct {
	Count, Bytes         int
	LabelsUnavailable    bool
	Items                []Summary
	FavoritesUnavailable bool
}

func List(base, query string) (SearchResult, error) {
	if !utf8.ValidString(query) || utf8.RuneCountInString(query) > 128 {
		return SearchResult{}, ErrInvalid
	}
	query = strings.ToLower(strings.TrimSpace(query))
	var result SearchResult
	err := withShelf(base, func(dir *securefs.Directory) error {
		var err error
		result, err = listLocked(base, dir, query)
		return err
	})
	return result, err
}

func listLocked(base string, dir *securefs.Directory, query string) (SearchResult, error) {
	entries, err := searchEntries(base, dir)
	if err != nil {
		return SearchResult{}, err
	}
	favorites, err := readFavorites(dir)
	deadlines, expiryErr := readExpiry(dir)
	if expiryErr == nil && err == nil {
		changed, cleanupErr := expireSelected(base, dir, entries, deadlines, favorites, time.Now())
		if cleanupErr != nil {
			return SearchResult{}, cleanupErr
		}
		if changed {
			var reloadErr error
			entries, reloadErr = searchEntries(base, dir)
			if reloadErr != nil {
				return SearchResult{}, reloadErr
			}
		}
	}
	labels, labelErr := readLabels(dir)
	result := SearchResult{LabelsUnavailable: labelErr != nil, Items: make([]Summary, 0, len(entries)), FavoritesUnavailable: err != nil}
	for _, entry := range entries {
		result.Count++
		result.Bytes += entry.bytes
		summary := entry.summary
		summary.Expires = deadlines[summary.ID]
		titleKey := entry.titleKey
		if l, ok := labels[summary.ID]; ok {
			summary.Title, summary.Folder, summary.Tags, summary.Category = l.Name, l.Folder, l.Tags, l.Category
			titleKey = strings.ToLower(l.Name + " " + l.Folder + " " + strings.Join(l.Tags, " "))
		}
		if query != "" && !strings.Contains(titleKey, query) && !strings.Contains(entry.textKey, query) {
			continue
		}
		summary.Favorite = favorites[summary.ID]
		result.Items = append(result.Items, summary)
	}
	slices.SortStableFunc(result.Items, func(a, b Summary) int {
		switch {
		case a.Favorite == b.Favorite:
			return 0
		case a.Favorite:
			return -1
		default:
			return 1
		}
	})
	return result, nil
}

func searchEntries(base string, dir *securefs.Directory) ([]searchEntry, error) {
	file, info, err := openDocument(dir)
	if err != nil || file == nil {
		searchCache = shelfSearchCache{}
		return nil, err
	}
	defer file.Close()
	if searchCache.base == base && sameShelfFile(searchCache.file, info) {
		return searchCache.entries, nil
	}
	searchCache = shelfSearchCache{}
	doc, err := decodeDocument(file)
	if err != nil {
		return nil, err
	}
	entries := indexItems(doc.Items)
	if after, err := file.Stat(); err == nil && sameShelfFile(info, after) {
		searchCache = shelfSearchCache{base: base, file: info, entries: entries}
	}
	return entries, nil
}

func indexItems(items []item) []searchEntry {
	entries := make([]searchEntry, 0, len(items))
	for _, item := range items {
		summary := summarize(item)
		entries = append(entries, searchEntry{bytes: len(item.Text) + len(item.PNG), summary: summary, originalText: item.Text, titleKey: strings.ToLower(item.Title), textKey: strings.ToLower(item.Text)})
	}
	return entries
}

func sameShelfFile(a, b os.FileInfo) bool {
	return a != nil && os.SameFile(a, b) && a.Size() == b.Size() && a.ModTime().Equal(b.ModTime())
}

func summarize(item item) Summary {
	summary := Summary{ID: item.ID, Title: item.Title, Kind: "png"}
	if item.Text != "" {
		summary.Kind = "text"
		summary.Preview = item.Text
		for offset, count := 0, 0; offset < len(item.Text); count++ {
			if count == 160 {
				summary.Preview = item.Text[:offset] + "…"
				break
			}
			_, size := utf8.DecodeRuneInString(item.Text[offset:])
			offset += size
		}
	}
	return summary
}
