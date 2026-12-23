package stdlsp

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/samber/lo"

	"go.lsp.dev/protocol"

	"github.com/n-r-w/asteria/internal/domain"
)

// decodedRawSymbol keeps both raw LSP payload shapes behind one adapter.
// This keeps shared mapping code format-agnostic.
type decodedRawSymbol struct {
	// documentSymbol stores hierarchical symbol payloads.
	documentSymbol *protocol.DocumentSymbol
	// symbolInformation stores flat symbol payloads.
	symbolInformation *protocol.SymbolInformation
}

// mapRawSymbolsToOverview decodes the LSP response shape and keeps the result contract stable for callers.
func mapRawSymbolsToOverview(
	relativePath string,
	depth int,
	rawSymbols []json.RawMessage,
	buildNamePath NamePathBuilder,
) (domain.GetSymbolsOverviewResult, error) {
	nodes, err := mapRawSymbolsToTree(relativePath, rawSymbols, buildNamePath, nil)
	if err != nil {
		return domain.GetSymbolsOverviewResult{}, err
	}

	result := domain.GetSymbolsOverviewResult{Symbols: make([]domain.SymbolLocation, 0)}
	appendNodeOverview(&result.Symbols, nodes, depth)
	sort.SliceStable(result.Symbols, func(leftIdx, rightIdx int) bool {
		left := result.Symbols[leftIdx]
		right := result.Symbols[rightIdx]
		if left.StartLine != right.StartLine {
			return left.StartLine < right.StartLine
		}
		if left.EndLine != right.EndLine {
			return left.EndLine < right.EndLine
		}
		if left.Path != right.Path {
			return left.Path < right.Path
		}

		return left.Kind < right.Kind
	})

	return result, nil
}

// mapRawSymbolsToTree decodes raw LSP symbols into one normalized tree that adapters can reuse.
func mapRawSymbolsToTree(
	relativePath string,
	rawSymbols []json.RawMessage,
	buildNamePath NamePathBuilder,
	keepDocumentSymbol DocumentSymbolFilterFunc,
) ([]*node, error) {
	builder := normalizeNamePathBuilder(buildNamePath)
	result := make([]*node, 0, len(rawSymbols))
	for _, rawSymbol := range rawSymbols {
		decodedSymbol, err := decodeRawSymbol(rawSymbol)
		if err != nil {
			return nil, err
		}

		treeNode := decodedSymbol.treeNode(relativePath, builder, keepDocumentSymbol)
		if treeNode == nil {
			continue
		}

		result = append(result, treeNode)
	}
	rebuildDuplicateNamePaths(result)

	return result, nil
}

// decodeRawSymbol decodes one raw LSP symbol into the shared shape used by overview and tree builders.
func decodeRawSymbol(rawSymbol json.RawMessage) (decodedRawSymbol, error) {
	fields := make(map[string]json.RawMessage)
	if err := json.Unmarshal(rawSymbol, &fields); err != nil {
		return decodedRawSymbol{}, fmt.Errorf("decode raw symbol: %w", err)
	}

	if _, hasLocation := fields["location"]; hasLocation {
		var symbol protocol.SymbolInformation
		if err := json.Unmarshal(rawSymbol, &symbol); err != nil {
			return decodedRawSymbol{}, fmt.Errorf("decode symbol information: %w", err)
		}

		return decodedRawSymbol{
			documentSymbol:    nil,
			symbolInformation: &symbol,
		}, nil
	}

	var symbol protocol.DocumentSymbol
	if err := json.Unmarshal(rawSymbol, &symbol); err != nil {
		return decodedRawSymbol{}, fmt.Errorf("decode document symbol: %w", err)
	}

	return decodedRawSymbol{
		documentSymbol:    &symbol,
		symbolInformation: nil,
	}, nil
}

// treeNode converts one decoded raw symbol into the normalized tree node shape.
func (s decodedRawSymbol) treeNode(
	relativePath string,
	buildNamePath NamePathBuilder,
	keepDocumentSymbol DocumentSymbolFilterFunc,
) *node {
	if s.symbolInformation != nil {
		return symbolInformationNode(relativePath, s.symbolInformation, buildNamePath)
	}

	return documentSymbolNode(relativePath, "", s.documentSymbol, buildNamePath, keepDocumentSymbol)
}

// overviewDepth shifts the requested depth by one when an adapter wraps a file under one root container symbol.
func overviewDepth(depth int, symbolTree []*node, expandSingleRoot bool) int {
	if expandSingleRoot && len(symbolTree) == 1 && len(symbolTree[0].Children) > 0 && depth < math.MaxInt {
		return depth + 1
	}

	return depth
}

// appendNodeOverview flattens one normalized tree into overview rows while preserving the requested descendant depth.
func appendNodeOverview(symbols *[]domain.SymbolLocation, nodes []*node, depth int) {
	for _, node := range nodes {
		startLine, endLine := inclusiveLineBounds(node.Range)
		*symbols = append(*symbols, domain.SymbolLocation{
			Kind:      node.Kind,
			Path:      node.NamePath,
			File:      node.RelativePath,
			StartLine: startLine,
			EndLine:   endLine,
		})
		if depth <= 0 {
			continue
		}

		appendNodeOverview(symbols, node.Children, depth-1)
	}
}

// collectMatchedNodesForRequest walks one normalized symbol tree and returns all distinct search matches.
func collectMatchedNodesForRequest(
	nodes []*node,
	matcher *namePathMatcher,
	depth int,
	includeKinds []int,
	excludeKinds []int,
) []*node {
	result := make([]*node, 0)
	matchSet := make(map[string]struct{})
	collectMatchedNodes(&result, nodes, matcher, depth, includeKinds, excludeKinds, matchSet)

	return result
}

// findUniqueNode resolves one unique symbol inside one file-local tree or returns a helpful ambiguity error.
func findUniqueNode(nodes []*node, namePath string) (*node, error) {
	matcher := newNamePathMatcher(namePath, false)
	candidates := collectMatchingNodes(nodes, matcher)
	if len(candidates) == 0 {
		return nil, domain.NewToolError(fmt.Sprintf("no symbol matches %q", namePath), nil)
	}
	if len(candidates) == 1 {
		return candidates[0], nil
	}

	rawNamePath := strings.TrimSpace(namePath)
	anchoredNamePath := strings.TrimPrefix(rawNamePath, "/")
	exactMatches := make([]*node, 0, len(candidates))
	for _, candidate := range candidates {
		// Accept either the exact unstripped path (for literal leading-slash symbols such as "/api")
		// or the anchored path without its leading "/"; if both match distinct symbols, report ambiguity.
		if candidate.NamePath == rawNamePath || candidate.NamePath == anchoredNamePath {
			exactMatches = append(exactMatches, candidate)
		}
	}
	if len(exactMatches) == 1 {
		return exactMatches[0], nil
	}

	descriptions := make([]string, 0, len(candidates))
	for _, candidate := range candidates {
		description := fmt.Sprintf(
			"%s (%s:%d)",
			candidate.NamePath,
			candidate.RelativePath,
			int(candidate.SelectionRange.Start.Line),
		)
		descriptions = append(descriptions, description)
	}
	sort.Strings(descriptions)

	return nil, domain.NewToolError(
		fmt.Sprintf(
			"multiple symbols match %q; use a more specific symbol_path. Candidates: %s",
			namePath,
			strings.Join(descriptions, ", "),
		),
		nil,
	)
}

// collectMatchingNodes gathers all tree nodes whose normalized name paths satisfy the requested matcher.
func collectMatchingNodes(nodes []*node, matcher *namePathMatcher) []*node {
	result := make([]*node, 0)
	for _, node := range nodes {
		if matcher.matches(node.NamePath) {
			result = append(result, node)
		}
		result = append(result, collectMatchingNodes(node.Children, matcher)...)
	}

	return result
}

// findContainingNode resolves the innermost symbol whose full range contains the requested position.
func findContainingNode(nodes []*node, position protocol.Position) (*node, bool) {
	for _, node := range nodes {
		if !positionInRange(position, node.Range) {
			continue
		}

		if child, ok := findContainingNode(node.Children, position); ok {
			return child, true
		}

		return node, true
	}

	return nil, false
}

// positionInRange checks LSP positions with an inclusive start and exclusive end, matching protocol range semantics.
func positionInRange(position protocol.Position, targetRange protocol.Range) bool {
	return comparePositions(position, targetRange.Start) >= 0 && comparePositions(position, targetRange.End) < 0
}

// comparePositions provides stable ordering for line/column comparisons without extra allocations.
func comparePositions(left, right protocol.Position) int {
	if left.Line != right.Line {
		if left.Line < right.Line {
			return -1
		}

		return 1
	}
	if left.Character < right.Character {
		return -1
	}
	if left.Character > right.Character {
		return 1
	}

	return 0
}

// rebuildDuplicateNamePaths ensures every node in one file-local tree has a unique NamePath.
// Sibling duplicates are resolved top-down first so disambiguated parents update descendant prefixes before
// child comparisons; a file-wide pass then disambiguates cross-level collisions caused by embedded slashes.
func rebuildDuplicateNamePaths(roots []*node) {
	disambiguated := make(map[*node]struct{})
	rewriteDuplicateSiblingPaths(roots, disambiguated)
	rewriteCrossLevelDuplicatePaths(roots, disambiguated)
}

// rewriteDuplicateSiblingPaths disambiguates colliding sibling paths in place and propagates updated prefixes
// to descendants before recursing into children.
func rewriteDuplicateSiblingPaths(nodes []*node, disambiguated map[*node]struct{}) {
	if len(nodes) == 0 {
		return
	}

	groupedByPath := make(map[string][]*node, len(nodes))
	for _, treeNode := range nodes {
		groupedByPath[treeNode.NamePath] = append(groupedByPath[treeNode.NamePath], treeNode)
	}

	for _, treeNode := range nodes {
		if len(groupedByPath[treeNode.NamePath]) > 1 {
			disambiguateNodePath(treeNode, disambiguated)
		}

		rewriteDuplicateSiblingPaths(treeNode.Children, disambiguated)
	}
}

// rewriteCrossLevelDuplicatePaths resolves remaining collisions across different depths in breadth-first order
// so shallower ancestors receive suffixes and propagate them to descendants before deeper collisions are checked.
func rewriteCrossLevelDuplicatePaths(roots []*node, disambiguated map[*node]struct{}) {
	for {
		ordered := flattenNodesBFS(roots)
		if !disambiguateFirstCrossLevelCollision(ordered, disambiguated) {
			return
		}
	}
}

// disambiguateFirstCrossLevelCollision rewrites the shallowest cross-level duplicate group that still has at
// least one undisambiguated node, ensuring termination even on degenerate identical-position LSP payloads.
func disambiguateFirstCrossLevelCollision(ordered []*node, disambiguated map[*node]struct{}) bool {
	groupedByPath := make(map[string][]*node, len(ordered))
	for _, treeNode := range ordered {
		groupedByPath[treeNode.NamePath] = append(groupedByPath[treeNode.NamePath], treeNode)
	}

	for _, treeNode := range ordered {
		group := groupedByPath[treeNode.NamePath]
		if len(group) <= 1 {
			continue
		}

		changed := false
		for _, collidingNode := range group {
			if disambiguateNodePath(collidingNode, disambiguated) {
				changed = true
			}
		}
		if changed {
			return true
		}
	}

	return false
}

// disambiguateNodePath appends one positional suffix to treeNode at most once and rewrites descendant prefixes.
func disambiguateNodePath(treeNode *node, disambiguated map[*node]struct{}) bool {
	if _, alreadyDisambiguated := disambiguated[treeNode]; alreadyDisambiguated {
		return false
	}

	oldPath := treeNode.NamePath
	newPath := disambiguatedNamePathComponent(oldPath, treeNode.SelectionRange.Start)
	treeNode.NamePath = newPath
	disambiguated[treeNode] = struct{}{}
	replaceDescendantPrefix(treeNode.Children, oldPath, newPath)

	return true
}

// replaceDescendantPrefix rewrites every descendant NamePath built under oldPrefix to use newPrefix.
func replaceDescendantPrefix(nodes []*node, oldPrefix, newPrefix string) {
	if oldPrefix == "" {
		return
	}

	prefix := oldPrefix + "/"
	replacement := newPrefix + "/"
	for _, treeNode := range nodes {
		if strings.HasPrefix(treeNode.NamePath, prefix) {
			treeNode.NamePath = replacement + treeNode.NamePath[len(prefix):]
		}
		replaceDescendantPrefix(treeNode.Children, oldPrefix, newPrefix)
	}
}

// flattenNodesBFS returns all nodes in breadth-first order so shallower levels precede deeper descendants.
func flattenNodesBFS(roots []*node) []*node {
	ordered := make([]*node, 0, len(roots))
	ordered = append(ordered, roots...)
	for index := 0; index < len(ordered); index++ {
		ordered = append(ordered, ordered[index].Children...)
	}

	return ordered
}

// disambiguatedNamePathComponent appends one stable 1-based line:character suffix to duplicate sibling names.
// The LSP position is 0-based, so both values are incremented for transport.
func disambiguatedNamePathComponent(baseName string, position protocol.Position) string {
	return fmt.Sprintf(
		"%s%s%d%s%d",
		baseName,
		namePathDiscriminatorSeparator,
		int(position.Line)+1,
		namePathDiscriminatorValueSeparator,
		int(position.Character)+1,
	)
}

// documentSymbolNode converts one hierarchical document symbol into the normalized search tree shape.
func documentSymbolNode(
	relativePath string,
	parentPath string,
	symbol *protocol.DocumentSymbol,
	buildNamePath NamePathBuilder,
	keepDocumentSymbol DocumentSymbolFilterFunc,
) *node {
	if symbol == nil || (keepDocumentSymbol != nil && !keepDocumentSymbol(symbol)) {
		return nil
	}

	namePath := buildNamePath(parentPath, symbol.Name)
	treeNode := &node{
		Kind:           int(symbol.Kind),
		NamePath:       namePath,
		RelativePath:   relativePath,
		Range:          symbol.Range,
		SelectionRange: symbol.SelectionRange,
		Children:       make([]*node, 0, len(symbol.Children)),
	}
	for childIndex := range symbol.Children {
		childNode := documentSymbolNode(
			relativePath,
			namePath,
			&symbol.Children[childIndex],
			buildNamePath,
			keepDocumentSymbol,
		)
		if childNode == nil {
			continue
		}

		treeNode.Children = append(treeNode.Children, childNode)
	}

	return treeNode
}

// symbolInformationNode converts flat symbol information into the normalized search tree shape.
func symbolInformationNode(
	relativePath string,
	symbol *protocol.SymbolInformation,
	buildNamePath NamePathBuilder,
) *node {
	parentPath := strings.TrimSpace(lo.FromPtr(symbol.ContainerName))

	return &node{
		Kind:         int(symbol.Kind),
		NamePath:     buildNamePath(parentPath, symbol.Name),
		RelativePath: relativePath,
		Range:        symbol.Location.Range,
		SelectionRange: protocol.Range{
			Start: symbol.Location.Range.Start,
			End:   symbol.Location.Range.Start,
		},
		Children: nil,
	}
}

// collectMatchedNodes preserves the previous adapter semantics while moving tree traversal into shared helpers.
func collectMatchedNodes(
	out *[]*node,
	nodes []*node,
	matcher *namePathMatcher,
	depth int,
	includeKinds []int,
	excludeKinds []int,
	matchSet map[string]struct{},
) {
	for _, node := range nodes {
		if matcher.matches(node.NamePath) && matchesKindFilters(node.Kind, includeKinds, excludeKinds) {
			appendMatchedNodeDescendants(out, node, depth, includeKinds, excludeKinds, matchSet)
		}

		collectMatchedNodes(out, node.Children, matcher, depth, includeKinds, excludeKinds, matchSet)
	}
}

// appendMatchedNodeDescendants flattens one matched symbol and the requested descendant depth into distinct nodes.
func appendMatchedNodeDescendants(
	out *[]*node,
	node *node,
	depth int,
	includeKinds []int,
	excludeKinds []int,
	matchSet map[string]struct{},
) {
	if node == nil {
		return
	}
	appendMatchedNode(out, node, includeKinds, excludeKinds, matchSet)
	if depth <= 0 {
		return
	}

	for _, child := range node.Children {
		appendMatchedNodeDescendants(out, child, depth-1, includeKinds, excludeKinds, matchSet)
	}
}

// appendMatchedNode appends one flattened symbol when it survives filters and has not been added yet.
func appendMatchedNode(
	out *[]*node,
	node *node,
	includeKinds []int,
	excludeKinds []int,
	matchSet map[string]struct{},
) {
	if !matchesKindFilters(node.Kind, includeKinds, excludeKinds) {
		return
	}

	matchKey := fmt.Sprintf(
		"%s\x00%s\x00%d",
		node.NamePath,
		node.RelativePath,
		int(node.SelectionRange.Start.Line)+1,
	)
	if _, exists := matchSet[matchKey]; exists {
		return
	}

	matchSet[matchKey] = struct{}{}
	*out = append(*out, node)
}

// normalizeNamePathBuilder keeps shared helpers usable even when one adapter does not need special normalization.
func normalizeNamePathBuilder(buildNamePath NamePathBuilder) NamePathBuilder {
	if buildNamePath != nil {
		return buildNamePath
	}

	return JoinNamePath
}
