// Package code128 can create Code128 barcodes
package code128

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/boombuler/barcode"
	"github.com/boombuler/barcode/utils"
)

func strToRunes(str string) []rune {
	result := make([]rune, utf8.RuneCountInString(str))
	i := 0
	for _, r := range str {
		result[i] = r
		i++
	}
	return result
}

// The three Code 128 code sets.
const (
	setA byte = iota + 1
	setB
	setC
)

// Preference ranks used to break ties between shortest symbol sequences.
// Lower is preferred. The order matches the historical encoder closely
// enough that unchanged inputs keep their previous symbol sequence wherever
// an equally short alternative exists.
const (
	rankDirect byte = iota
	rankLatchB
	rankLatchA
	rankLatchC
	rankShift
	rankStartB
	rankStartA
	rankStartC
)

// codeSetValue returns the code word for r in setA or setB. FNC1..FNC4 are
// handled separately because their values differ between the sets.
func codeSetValue(set byte, r rune) (byte, bool) {
	switch r {
	case FNC1, FNC2, FNC3, FNC4:
		return 0, false
	}
	table := aTable
	if set == setB {
		table = bTable
	}
	idx := strings.IndexRune(table, r)
	if idx < 0 {
		return 0, false
	}
	return byte(idx), true
}

// fncValue returns the code word for an FNC rune in the given set.
func fncValue(set byte, r rune) (byte, bool) {
	switch r {
	case FNC1:
		return 102, true
	case FNC2:
		return 97, true
	case FNC3:
		return 96, true
	case FNC4:
		if set == setA {
			return 101, true
		}
		return 100, true
	}
	return 0, false
}

// valueInSet returns the code word for r in setA or setB, including FNC values.
func valueInSet(set byte, r rune) (byte, bool) {
	if code, ok := fncValue(set, r); ok {
		return code, true
	}
	return codeSetValue(set, r)
}

// withinSet reports whether r is representable in setA or setB.
func withinSet(set byte, r rune) bool {
	_, ok := valueInSet(set, r)
	return ok
}

// isDigit reports whether r is an ASCII digit.
func isDigit(r rune) bool {
	return r >= '0' && r <= '9'
}

// digitPairAt returns the code word for the digit pair starting at i in set C.
// A single FNC1 may replace a digit pair, as specified for Code 128.
func digitPairAt(content []rune, i int) (code byte, width int, ok bool) {
	if i >= len(content) {
		return 0, 0, false
	}
	if content[i] == FNC1 {
		return 102, 1, true
	}
	if i+1 < len(content) && isDigit(content[i]) && isDigit(content[i+1]) {
		return byte((content[i]-'0')*10 + (content[i+1] - '0')), 2, true
	}
	return 0, 0, false
}

// encodeState is a node of the shortest-path search: the current code set and
// the number of content runes already encoded.
type encodeState struct {
	set byte
	pos int
}

// encodeNode is one reached state and the edge that reached it. Paths are
// reconstructed from the predecessor chain, so a node does not store a copy
// of the symbols so far. Code 128 edges emit at most two symbols (SHIFT and
// the shifted symbol).
type encodeNode struct {
	state   encodeState
	cost    int
	from    int // index into symbolPath's node slice, -1 for the start
	rank    byte
	code    [2]byte
	codeLen byte
}

// rankChain writes the preference ranks from the start to node idx into buf,
// in path order, and returns the used prefix. The virtual start node has no
// rank of its own, so the chain holds one rank per edge. buf must be large
// enough for any path; callers size it from the search bounds.
func rankChain(nodes []encodeNode, idx int, buf []byte) []byte {
	n := 0
	for ; nodes[idx].from >= 0; idx = nodes[idx].from {
		buf[n] = nodes[idx].rank
		n++
	}
	for l, r := 0, n-1; l < r; l, r = l+1, r-1 {
		buf[l], buf[r] = buf[r], buf[l]
	}
	return buf[:n]
}

// betterNode reports whether node a is a better way to reach a state than
// node b. A lower cost always wins; between equally short paths the preference
// ranks decide. Equal ranks keep the first node, which is deterministic
// because the search order is fixed. bufA and bufB are scratch space.
func betterNode(nodes []encodeNode, a, b int, bufA, bufB []byte) bool {
	if nodes[a].cost != nodes[b].cost {
		return nodes[a].cost < nodes[b].cost
	}
	ra := rankChain(nodes, a, bufA)
	rb := rankChain(nodes, b, bufB)
	for i := 0; i < len(ra) && i < len(rb); i++ {
		if ra[i] != rb[i] {
			return ra[i] < rb[i]
		}
	}
	return len(ra) < len(rb)
}

// symbolPath finds the shortest sequence of Code 128 code words for content,
// including the start symbol but excluding the checksum and stop symbol.
// It returns nil if content cannot be encoded.
func symbolPath(content []rune) []byte {
	// Every edge advances the position or changes the set, so a shortest path
	// visits at most 3*(len(content)+1) states and has at most that many
	// edges. One slot of slack keeps the bounds obviously safe.
	maxDepth := 3*(len(content)+1) + 1
	scratch := make([]byte, 2*maxDepth)

	nodes := make([]encodeNode, 0, 5*maxDepth)
	nodes = append(nodes, encodeNode{
		state: encodeState{set: 0, pos: 0}, // 0 is "no start symbol chosen yet"
		from:  -1,
	})
	best := map[encodeState]int{{set: 0, pos: 0}: 0}
	settled := map[encodeState]bool{}
	frontier := []int{0}

	add := func(from int, set byte, pos int, rank byte, code1, code2 byte, codeLen byte) {
		to := encodeState{set: set, pos: pos}
		if settled[to] {
			return
		}
		idx := len(nodes)
		nodes = append(nodes, encodeNode{
			state:   to,
			cost:    nodes[from].cost + int(codeLen),
			from:    from,
			rank:    rank,
			code:    [2]byte{code1, code2},
			codeLen: codeLen,
		})
		if old, ok := best[to]; !ok || betterNode(nodes, idx, old, scratch[:maxDepth], scratch[maxDepth:]) {
			best[to] = idx
			frontier = append(frontier, idx)
		}
	}

	for len(frontier) > 0 {
		// The graph has at most 3*(len(content)+1) states, so picking the
		// best frontier entry with a linear scan is plenty.
		bestIdx := 0
		for i := range frontier {
			if betterNode(nodes, frontier[i], frontier[bestIdx], scratch[:maxDepth], scratch[maxDepth:]) {
				bestIdx = i
			}
		}
		cur := frontier[bestIdx]
		frontier = append(frontier[:bestIdx], frontier[bestIdx+1:]...)
		state := nodes[cur].state
		// A state can be queued more than once; only the best node for it
		// may be expanded.
		if cur != best[state] || settled[state] {
			continue
		}
		settled[state] = true
		if state.pos == len(content) {
			continue
		}

		r := content[state.pos]
		switch state.set {
		case 0:
			add(cur, setB, state.pos, rankStartB, startBSymbol, 0, 1)
			add(cur, setA, state.pos, rankStartA, startASymbol, 0, 1)
			add(cur, setC, state.pos, rankStartC, startCSymbol, 0, 1)

		case setC:
			// A code set C symbol encodes one digit pair or one FNC1.
			if code, width, ok := digitPairAt(content, state.pos); ok {
				add(cur, setC, state.pos+width, rankDirect, code, 0, 1)
			}
			// Leaving set C to reach characters that are not a digit pair.
			if withinSet(setB, r) {
				add(cur, setB, state.pos, rankLatchB, codeBSymbol, 0, 1)
			}
			if withinSet(setA, r) {
				add(cur, setA, state.pos, rankLatchA, codeASymbol, 0, 1)
			}

		case setA, setB:
			other := setA
			otherRank := rankLatchA
			if state.set == setA {
				other = setB
				otherRank = rankLatchB
			}
			// Encode the rune in the current set.
			if code, ok := valueInSet(state.set, r); ok {
				add(cur, state.set, state.pos+1, rankDirect, code, 0, 1)
			}
			// A single character may be shifted into the other set. The
			// shift returns to the current set afterwards.
			if code, ok := valueInSet(other, r); ok {
				add(cur, state.set, state.pos+1, rankShift, 98, code, 2)
			}
			// Latch to the other A/B set for a run of its characters.
			if withinSet(other, r) {
				latch := codeASymbol
				if other == setB {
					latch = codeBSymbol
				}
				add(cur, other, state.pos, otherRank, latch, 0, 1)
			}
			// Latch into set C to encode digit pairs more compactly.
			if _, _, ok := digitPairAt(content, state.pos); ok {
				add(cur, setC, state.pos, rankLatchC, codeCSymbol, 0, 1)
			}
		}
	}

	end := -1
	for _, set := range []byte{setA, setB, setC} {
		if idx, ok := best[encodeState{set: set, pos: len(content)}]; ok {
			if end < 0 || betterNode(nodes, idx, end, scratch[:maxDepth], scratch[maxDepth:]) {
				end = idx
			}
		}
	}
	if end < 0 {
		return nil
	}

	// Collect the edge symbols by walking the predecessor chain backwards.
	// Each chunk keeps its own order, so chunks are reversed, not bytes.
	var chunks [][]byte
	for idx := end; nodes[idx].from >= 0; idx = nodes[idx].from {
		chunks = append(chunks, nodes[idx].code[:nodes[idx].codeLen])
	}
	var symbols []byte
	for i := len(chunks) - 1; i >= 0; i-- {
		symbols = append(symbols, chunks[i]...)
	}
	return symbols
}

// shouldUseCTable reports whether the historical encoder would enter set C at
// the start of nextRunes. It is kept for tests; symbolPath decides set changes
// by finding the shortest overall encoding instead.
func shouldUseCTable(nextRunes []rune, curEncoding byte) bool {
	requiredDigits := 4
	if curEncoding == startCSymbol {
		requiredDigits = 2
	}
	if len(nextRunes) < requiredDigits {
		return false
	}
	for i := 0; i < requiredDigits; i++ {
		if i%2 == 0 && nextRunes[i] == FNC1 {
			requiredDigits++
			if len(nextRunes) < requiredDigits {
				return false
			}
			continue
		}
		if nextRunes[i] < '0' || nextRunes[i] > '9' {
			return false
		}
	}
	return true
}

func tableHasRune(table string, r rune) bool {
	return strings.ContainsRune(table, r) || r == FNC1 || r == FNC2 || r == FNC3 || r == FNC4
}

// shouldUseATable reports whether the historical encoder would pick set A at
// the start of nextRunes. It is kept for tests; see shouldUseCTable.
func shouldUseATable(nextRunes []rune, curEncoding byte) bool {
	nextRune := nextRunes[0]
	if !tableHasRune(bTable, nextRune) || curEncoding == startASymbol {
		return tableHasRune(aTable, nextRune)
	}
	if curEncoding == 0 {
		for _, r := range nextRunes {
			if tableHasRune(abTable, r) {
				continue
			}
			if strings.ContainsRune(aOnlyTable, r) {
				return true
			}
			break
		}
	}
	return false
}

// Encode creates a Code 128 barcode for the given content and color scheme
func EncodeWithColor(content string, color barcode.ColorScheme) (barcode.BarcodeIntCS, error) {
	contentRunes := strToRunes(content)
	if len(contentRunes) <= 0 || len(contentRunes) > 80 {
		return nil, fmt.Errorf("content length should be between 1 and 80 runes but got %d", len(contentRunes))
	}
	idxList := symbolPath(contentRunes)

	if idxList == nil {
		return nil, fmt.Errorf("%q could not be encoded", content)
	}

	result := new(utils.BitList)
	sum := 0
	for i, idx := range idxList {
		if i == 0 {
			sum = int(idx)
		} else {
			sum += i * int(idx)
		}
		result.AddBit(encodingTable[idx]...)
	}
	sum = sum % 103
	result.AddBit(encodingTable[sum]...)
	result.AddBit(encodingTable[stopSymbol]...)
	return utils.New1DCodeIntCheckSumWithColor(barcode.TypeCode128, content, result, sum, color), nil
}

// Encode creates a Code 128 barcode for the given content
func Encode(content string) (barcode.BarcodeIntCS, error) {
	return EncodeWithColor(content, barcode.ColorScheme16)
}

func EncodeWithoutChecksum(content string) (barcode.Barcode, error) {
	return EncodeWithoutChecksumWithColor(content, barcode.ColorScheme16)
}

func EncodeWithoutChecksumWithColor(content string, color barcode.ColorScheme) (barcode.Barcode, error) {
	contentRunes := strToRunes(content)
	if len(contentRunes) <= 0 || len(contentRunes) > 80 {
		return nil, fmt.Errorf("content length should be between 1 and 80 runes but got %d", len(contentRunes))
	}
	idxList := symbolPath(contentRunes)

	if idxList == nil {
		return nil, fmt.Errorf("%q could not be encoded", content)
	}

	result := new(utils.BitList)
	for _, idx := range idxList {
		result.AddBit(encodingTable[idx]...)
	}
	result.AddBit(encodingTable[stopSymbol]...)
	return utils.New1DCodeWithColor(barcode.TypeCode128, content, result, color), nil
}
