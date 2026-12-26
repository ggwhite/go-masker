package masker

import (
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
)

// TrieNode 是 trie 資料結構中的節點。
type TrieNode struct {
	children map[rune]*TrieNode
	isEnd    bool
}

// AbuseTrie 是儲存髒話／敏感詞的 trie 資料結構。
type AbuseTrie struct {
	root *TrieNode
}

// NewAbuseTrie 建立一個空的 trie。
func NewAbuseTrie() *AbuseTrie {
	return &AbuseTrie{root: &TrieNode{}}
}

// Insert 將一個詞加入 trie，加入前會轉小寫並去除前後空白。
func (t *AbuseTrie) Insert(word string) {
	if word == "" {
		return
	}
	node := t.root
	for _, char := range normalizeWord(word) {
		next := node.children[char]
		if next == nil {
			next = &TrieNode{}
			if node.children == nil {
				node.children = map[rune]*TrieNode{}
			}
			node.children[char] = next
		}
		node = next
	}
	node.isEnd = true
}

// InsertAll 將多個詞一次加入 trie。
func (t *AbuseTrie) InsertAll(words []string) {
	for _, word := range words {
		t.Insert(word)
	}
}

// Contains 檢查某個詞是否存在於 trie。
func (t *AbuseTrie) Contains(word string) bool {
	node := t.root
	for _, char := range normalizeWord(word) {
		if node = node.children[char]; node == nil {
			return false
		}
	}
	return word != "" && node.isEnd
}

func normalizeWord(word string) string {
	return strings.ToLower(strings.TrimSpace(word))
}

// hits 回報 token 去除標點後是否命中字典。
func (t *AbuseTrie) hits(token string) bool {
	word := cleanWord(token)
	return word != "" && t.Contains(word)
}

// findAbuseWords 找出文字中所有命中字典的詞。
func (t *AbuseTrie) findAbuseWords(text string) []string {
	var found []string
	for _, token := range strings.Fields(text) {
		if t.hits(token) {
			found = append(found, token)
		}
	}
	return found
}

// cleanWord 去除標點並轉小寫，只保留字母與數字。
func cleanWord(word string) string {
	return strings.Map(func(char rune) rune {
		if unicode.IsLetter(char) || unicode.IsDigit(char) {
			return unicode.ToLower(char)
		}
		return -1
	}, word)
}

// AbuseMasker 是以字典命中後遮罩髒話／敏感詞的 masker。
// 須先載入詞典（透過 AddWords / AddWord 或 NewAbuseMaskerWithWords）才會遮罩，空字典時原樣回傳。
// 所有 exported 方法皆可安全並行使用。
type AbuseMasker struct {
	mu   sync.RWMutex
	trie *AbuseTrie
	mask string
}

// NewAbuseMasker 建立一個空字典的 abuse masker，並指定遮罩字元。
func NewAbuseMasker(maskChar string) *AbuseMasker {
	return &AbuseMasker{trie: NewAbuseTrie(), mask: maskChar}
}

// NewAbuseMaskerWithWords 建立一個預先載入詞典的 abuse masker，並指定遮罩字元。
func NewAbuseMaskerWithWords(maskChar string, words []string) *AbuseMasker {
	m := NewAbuseMasker(maskChar)
	m.trie.InsertAll(words)
	return m
}

// AddWords 將多個敏感詞加入 masker。
func (m *AbuseMasker) AddWords(words []string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.trie.InsertAll(words)
}

// AddWord 將單一敏感詞加入 masker。
func (m *AbuseMasker) AddWord(word string) {
	m.AddWords([]string{word})
}

// Mask 遮罩文字中命中字典的敏感詞。
// 只有以空白分隔的完整 token 會被遮罩，較長字內的子字串不會被遮罩。
// 空字典時原樣回傳。
// Example:
//
//	m := NewAbuseMaskerWithWords("*", []string{"bad", "terrible"})
//	m.Mask("This is a bad word and terrible") // returns "This is a *** word and ********"
func (m *AbuseMasker) Mask(text string) string {
	m.mu.RLock()
	defer m.mu.RUnlock()

	text = validText(text)
	out := make([]byte, 0, len(text))
	for text != "" {
		end := strings.IndexFunc(text, unicode.IsSpace)
		if end < 0 {
			end = len(text)
		}
		if token := text[:end]; m.trie.hits(token) {
			out = appendRepeat(out, m.mask, utf8.RuneCountInString(token))
		} else {
			out = append(out, token...)
		}
		// 連同後面的一個空白字元一起輸出
		next := end + runeIndex(text[end:], 1)
		out = append(out, text[end:next]...)
		text = text[next:]
	}
	return string(out)
}

// ContainsAbuse 檢查文字是否含有任何命中字典的敏感詞。
func (m *AbuseMasker) ContainsAbuse(text string) bool {
	return len(m.GetAbuseWords(text)) > 0
}

// GetAbuseWords 回傳文字中所有命中字典的敏感詞。
func (m *AbuseMasker) GetAbuseWords(text string) []string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.trie.findAbuseWords(text)
}
