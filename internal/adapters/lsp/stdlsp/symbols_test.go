package stdlsp

import (
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.lsp.dev/protocol"

	"github.com/n-r-w/asteria/internal/adapters/lsp/helpers"
	"github.com/n-r-w/asteria/internal/domain"
)

// TestNamePathMatcherMatchesPatterns proves that the matcher follows the supported simple, suffix,
// absolute, and substring rules for the last path segment.
func TestNamePathMatcherMatchesPatterns(t *testing.T) {
	t.Parallel()

	matcher := newNamePathMatcher("FixtureBucket/Describe", false)
	assert.True(t, matcher.matches("FixtureBucket/Describe"))
	assert.True(t, matcher.matches("pkg/FixtureBucket/Describe"))
	assert.True(t, matcher.matches("FixtureBucket/Describe@19:4"))
	assert.False(t, matcher.matches("FixtureBucket/MeasureDepth"))

	absMatcher := newNamePathMatcher("/FixtureBucket/Describe", false)
	assert.True(t, absMatcher.matches("FixtureBucket/Describe"))
	assert.True(t, absMatcher.matches("FixtureBucket/Describe@19:4"))
	assert.False(t, absMatcher.matches("pkg/FixtureBucket/Describe"))

	disambiguatedAbsMatcher := newNamePathMatcher("/FixtureBucket/Describe@19:4", false)
	assert.True(t, disambiguatedAbsMatcher.matches("FixtureBucket/Describe@19:4"))
	assert.False(t, disambiguatedAbsMatcher.matches("FixtureBucket/Describe@20:4"))

	substringMatcher := newNamePathMatcher("FixtureBucket/Desc", true)
	assert.True(t, substringMatcher.matches("FixtureBucket/Describe"))
	assert.True(t, substringMatcher.matches("FixtureBucket/Describe@19:4"))
	assert.False(t, substringMatcher.matches("FixtureBucket/MeasureDepth"))
}

// TestFindContainingNodePrefersInnermost proves that reference resolution maps a position
// to the closest enclosing symbol instead of a broader parent container.
func TestFindContainingNodePrefersInnermost(t *testing.T) {
	t.Parallel()

	root := &node{
		Kind:         int(protocol.SymbolKindFunction),
		NamePath:     "UseMakeBucketTwice",
		RelativePath: "references.go",
		Range: protocol.Range{
			Start: protocol.Position{Line: 1, Character: 0},
			End:   protocol.Position{Line: 8, Character: 1},
		},
		SelectionRange: protocol.Range{
			Start: protocol.Position{Line: 1, Character: 5},
			End:   protocol.Position{Line: 1, Character: 23},
		},
		Children: []*node{{
			Kind:         int(protocol.SymbolKindVariable),
			NamePath:     "UseMakeBucketTwice/right",
			RelativePath: "references.go",
			Range: protocol.Range{
				Start: protocol.Position{Line: 3, Character: 1},
				End:   protocol.Position{Line: 3, Character: 33},
			},
			SelectionRange: protocol.Range{
				Start: protocol.Position{Line: 3, Character: 1},
				End:   protocol.Position{Line: 3, Character: 6},
			},
			Children: nil,
		}},
	}

	match, ok := findContainingNode([]*node{root}, protocol.Position{Line: 3, Character: 20})
	require.True(t, ok)
	assert.Equal(t, "UseMakeBucketTwice/right", match.NamePath)
}

// TestMapRawSymbolsToOverviewRespectsDepth proves that overview mapping keeps top-level symbols
// and only includes descendants up to the requested depth.
func TestMapRawSymbolsToOverviewRespectsDepth(t *testing.T) {
	t.Parallel()

	rawSymbols := mustRawMessages(t, []protocol.DocumentSymbol{{
		Name:       "Service",
		Detail:     nil,
		Kind:       protocol.SymbolKindStruct,
		Tags:       nil,
		Deprecated: nil,
		Range: protocol.Range{
			Start: protocol.Position{Line: 0, Character: 0},
			End:   protocol.Position{Line: 20, Character: 0},
		},
		SelectionRange: protocol.Range{
			Start: protocol.Position{Line: 1, Character: 5},
			End:   protocol.Position{Line: 1, Character: 12},
		},
		Children: []protocol.DocumentSymbol{{
			Name:       "GetSymbolsOverview",
			Detail:     nil,
			Kind:       protocol.SymbolKindMethod,
			Tags:       nil,
			Deprecated: nil,
			Range: protocol.Range{
				Start: protocol.Position{Line: 4, Character: 0},
				End:   protocol.Position{Line: 10, Character: 0},
			},
			SelectionRange: protocol.Range{
				Start: protocol.Position{Line: 4, Character: 5},
				End:   protocol.Position{Line: 4, Character: 23},
			},
			Children: []protocol.DocumentSymbol{{
				Name:       "request",
				Detail:     nil,
				Kind:       protocol.SymbolKindVariable,
				Tags:       nil,
				Deprecated: nil,
				Range: protocol.Range{
					Start: protocol.Position{Line: 6, Character: 0},
					End:   protocol.Position{Line: 6, Character: 7},
				},
				SelectionRange: protocol.Range{
					Start: protocol.Position{Line: 6, Character: 1},
					End:   protocol.Position{Line: 6, Character: 8},
				},
				Children: nil,
			}},
		}},
	}})

	depthZero, err := mapRawSymbolsToOverview("fixture.go", 0, rawSymbols, JoinNamePath)
	require.NoError(t, err)
	depthOne, err := mapRawSymbolsToOverview("fixture.go", 1, rawSymbols, JoinNamePath)
	require.NoError(t, err)

	service, ok := helpers.FindOverviewSymbol(depthZero.Symbols, "Service")
	require.True(t, ok)
	assert.Equal(t, 0, service.StartLine)
	assert.Equal(t, 19, service.EndLine)
	assert.Equal(t, "fixture.go", service.File)
	_, ok = helpers.FindOverviewSymbol(depthZero.Symbols, "Service/GetSymbolsOverview")
	assert.False(t, ok)

	method, ok := helpers.FindOverviewSymbol(depthOne.Symbols, "Service/GetSymbolsOverview")
	require.True(t, ok)
	assert.Equal(t, 4, method.StartLine)
	assert.Equal(t, 9, method.EndLine)
	assert.Equal(t, int(protocol.SymbolKindMethod), method.Kind)
	_, ok = helpers.FindOverviewSymbol(depthOne.Symbols, "Service/GetSymbolsOverview/request")
	assert.False(t, ok)
}

// TestMapRawSymbolsToOverviewBuildsBestEffortNamePath proves that flat symbol responses still
// produce usable overview entries when the server does not return a hierarchy.
func TestMapRawSymbolsToOverviewBuildsBestEffortNamePath(t *testing.T) {
	t.Parallel()

	rawSymbols := mustRawMessages(t, []protocol.SymbolInformation{{
		Name:          "GetSymbolsOverview",
		Kind:          protocol.SymbolKindMethod,
		Tags:          nil,
		ContainerName: new("Service"),
		Deprecated:    nil,
		Location: protocol.Location{
			URI: "",
			Range: protocol.Range{
				Start: protocol.Position{Line: 8, Character: 2},
				End:   protocol.Position{Line: 12, Character: 0},
			},
		},
	}})

	result, err := mapRawSymbolsToOverview("fixture.go", 0, rawSymbols, JoinNamePath)
	require.NoError(t, err)

	location, ok := helpers.FindOverviewSymbol(result.Symbols, "Service/GetSymbolsOverview")
	require.True(t, ok)
	assert.Equal(t, 8, location.StartLine)
	assert.Equal(t, 11, location.EndLine)
	assert.Equal(t, "fixture.go", location.File)
	assert.Equal(t, int(protocol.SymbolKindMethod), location.Kind)
}

// TestMapRawSymbolsToTreeBuildsBestEffortNode proves that flat symbol responses still produce
// addressable tree nodes when the server does not return a hierarchy.
func TestMapRawSymbolsToTreeBuildsBestEffortNode(t *testing.T) {
	t.Parallel()

	rawSymbols := mustRawMessages(t, []protocol.SymbolInformation{
		{
			Name:          "GetSymbolsOverview",
			Kind:          protocol.SymbolKindMethod,
			Tags:          nil,
			ContainerName: new("Service"),
			Deprecated:    nil,
			Location: protocol.Location{
				URI: "",
				Range: protocol.Range{
					Start: protocol.Position{Line: 8, Character: 2},
					End:   protocol.Position{Line: 12, Character: 0},
				},
			},
		},
		{
			Name:          "operator/=",
			Kind:          protocol.SymbolKindOperator,
			Tags:          nil,
			ContainerName: new("Matrix"),
			Deprecated:    nil,
			Location: protocol.Location{
				URI: "",
				Range: protocol.Range{
					Start: protocol.Position{Line: 14, Character: 2},
					End:   protocol.Position{Line: 16, Character: 0},
				},
			},
		},
	})

	nodes, err := mapRawSymbolsToTree("fixture.go", rawSymbols, JoinNamePath, nil)
	require.NoError(t, err)
	require.Len(t, nodes, 2)
	assert.Equal(t, "Service/GetSymbolsOverview", nodes[0].NamePath)
	assert.Equal(t, "fixture.go", nodes[0].RelativePath)
	assert.Equal(t, uint32(8), nodes[0].SelectionRange.Start.Line)
	assert.Equal(t, "Matrix/operator/=", nodes[1].NamePath)
}

// TestMapRawSymbolsToTreeDisambiguatesDuplicateSiblingPaths proves that duplicate siblings become
// uniquely addressable in the exported path contract instead of colliding on the same final segment.
func TestMapRawSymbolsToTreeDisambiguatesDuplicateSiblingPaths(t *testing.T) {
	t.Parallel()

	rawSymbols := mustRawMessages(t, []protocol.DocumentSymbol{{
		Name:       "execute",
		Detail:     nil,
		Kind:       protocol.SymbolKindFunction,
		Tags:       nil,
		Deprecated: nil,
		Range: protocol.Range{
			Start: protocol.Position{Line: 0, Character: 0},
			End:   protocol.Position{Line: 11, Character: 1},
		},
		SelectionRange: protocol.Range{
			Start: protocol.Position{Line: 0, Character: 16},
			End:   protocol.Position{Line: 0, Character: 23},
		},
		Children: []protocol.DocumentSymbol{
			{
				Name:       "notification",
				Detail:     nil,
				Kind:       protocol.SymbolKindVariable,
				Tags:       nil,
				Deprecated: nil,
				Range: protocol.Range{
					Start: protocol.Position{Line: 2, Character: 8},
					End:   protocol.Position{Line: 3, Character: 32},
				},
				SelectionRange: protocol.Range{
					Start: protocol.Position{Line: 2, Character: 14},
					End:   protocol.Position{Line: 2, Character: 26},
				},
				Children: nil,
			},
			{
				Name:       "notification",
				Detail:     nil,
				Kind:       protocol.SymbolKindVariable,
				Tags:       nil,
				Deprecated: nil,
				Range: protocol.Range{
					Start: protocol.Position{Line: 6, Character: 4},
					End:   protocol.Position{Line: 7, Character: 28},
				},
				SelectionRange: protocol.Range{
					Start: protocol.Position{Line: 6, Character: 10},
					End:   protocol.Position{Line: 6, Character: 22},
				},
				Children: nil,
			},
		},
	}})

	nodes, err := mapRawSymbolsToTree("fixture.ts", rawSymbols, JoinNamePath, nil)
	require.NoError(t, err)
	require.Len(t, nodes, 1)
	require.Len(t, nodes[0].Children, 2)
	assert.Equal(t, "execute/notification@3:15", nodes[0].Children[0].NamePath)
	assert.Equal(t, "execute/notification@7:11", nodes[0].Children[1].NamePath)
}

// TestCollectMatchedNodesFlattensRequestedDepth proves that shared traversal returns the match
// and only the requested descendant depth, while keeping duplicates out.
func TestCollectMatchedNodesFlattensRequestedDepth(t *testing.T) {
	t.Parallel()

	nodes := []*node{{
		Kind:         int(protocol.SymbolKindStruct),
		NamePath:     "Service",
		RelativePath: "fixture.go",
		Range:        protocol.Range{},
		SelectionRange: protocol.Range{
			Start: protocol.Position{Line: 1, Character: 5},
			End:   protocol.Position{Line: 1, Character: 12},
		},
		Children: []*node{{
			Kind:         int(protocol.SymbolKindMethod),
			NamePath:     "Service/GetSymbolsOverview",
			RelativePath: "fixture.go",
			Range:        protocol.Range{},
			SelectionRange: protocol.Range{
				Start: protocol.Position{Line: 4, Character: 5},
				End:   protocol.Position{Line: 4, Character: 23},
			},
			Children: []*node{{
				Kind:         int(protocol.SymbolKindVariable),
				NamePath:     "Service/GetSymbolsOverview/request",
				RelativePath: "fixture.go",
				Range:        protocol.Range{},
				SelectionRange: protocol.Range{
					Start: protocol.Position{Line: 6, Character: 1},
					End:   protocol.Position{Line: 6, Character: 8},
				},
				Children: nil,
			}},
		}},
	}}

	matched := collectMatchedNodesForRequest(
		nodes,
		newNamePathMatcher("Service", false),
		1,
		nil,
		nil,
	)

	require.Len(t, matched, 2)
	assert.Equal(t, "Service", matched[0].NamePath)
	assert.Equal(t, "Service/GetSymbolsOverview", matched[1].NamePath)
}

// TestFindUniqueNodeSuggestsCandidates makes ambiguity errors actionable for the next query.
func TestFindUniqueNodeSuggestsCandidates(t *testing.T) {
	t.Parallel()

	_, err := findUniqueNode([]*node{
		{
			Kind:         int(protocol.SymbolKindMethod),
			NamePath:     "Service/Register",
			RelativePath: "fixture.go",
			Range:        protocol.Range{},
			SelectionRange: protocol.Range{
				Start: protocol.Position{Line: 4, Character: 1},
				End:   protocol.Position{Line: 4, Character: 9},
			},
			Children: nil,
		},
		{
			Kind:         int(protocol.SymbolKindMethod),
			NamePath:     "Server/Register",
			RelativePath: "fixture.go",
			Range:        protocol.Range{},
			SelectionRange: protocol.Range{
				Start: protocol.Position{Line: 14, Character: 1},
				End:   protocol.Position{Line: 14, Character: 9},
			},
			Children: nil,
		},
	}, "Register")
	require.Error(t, err)
	require.ErrorContains(t, err, `multiple symbols match "Register"`)
	require.ErrorContains(t, err, `use a more specific symbol_path`)
	require.ErrorContains(t, err, `Candidates:`)
	require.ErrorContains(t, err, `Service/Register (fixture.go:4)`)
	require.ErrorContains(t, err, `Server/Register (fixture.go:14)`)
}

// TestGroupReferenceMatchesKeepsOneRepresentativeReference proves that grouped references keep one
// deterministic representative reference snippet for each referencing symbol.
func TestGroupReferenceMatchesKeepsOneRepresentativeReference(t *testing.T) {
	t.Parallel()

	matches := []referenceMatch{
		{
			Container: domain.SymbolLocation{
				Kind:      int(protocol.SymbolKindFunction),
				Path:      "UseMakeBucketTwice",
				File:      "references.go",
				StartLine: 2,
				EndLine:   6,
			},
			Evidence: referenceEvidenceCandidate{
				StartLine:        3,
				EndLine:          3,
				ContentStartLine: 3,
				ContentEndLine:   3,
				Column:           10,
				Content:          "3: MakeBucket()",
			},
		},
		{
			Container: domain.SymbolLocation{
				Kind:      int(protocol.SymbolKindFunction),
				Path:      "UseMakeBucketTwice",
				File:      "references.go",
				StartLine: 2,
				EndLine:   6,
			},
			Evidence: referenceEvidenceCandidate{
				StartLine:        3,
				EndLine:          3,
				ContentStartLine: 3,
				ContentEndLine:   3,
				Column:           10,
				Content:          "3: MakeBucket()",
			},
		},
		{
			Container: domain.SymbolLocation{
				Kind:      int(protocol.SymbolKindFunction),
				Path:      "UseMakeBucketTwice",
				File:      "references.go",
				StartLine: 2,
				EndLine:   6,
			},
			Evidence: referenceEvidenceCandidate{
				StartLine:        3,
				EndLine:          3,
				ContentStartLine: 3,
				ContentEndLine:   3,
				Column:           18,
				Content:          "3: MakeBucket(MakeBucket())",
			},
		},
		{
			Container: domain.SymbolLocation{
				Kind:      int(protocol.SymbolKindFunction),
				Path:      "UseMakeBucketTwice",
				File:      "references.go",
				StartLine: 2,
				EndLine:   6,
			},
			Evidence: referenceEvidenceCandidate{
				StartLine:        5,
				EndLine:          5,
				ContentStartLine: 5,
				ContentEndLine:   5,
				Column:           4,
				Content:          "5: MakeBucket()",
			},
		},
	}

	grouped := groupReferenceMatches(matches)

	require.Len(t, grouped, 1)
	assert.Equal(t, 3, grouped[0].ContentStartLine)
	assert.Equal(t, 3, grouped[0].ContentEndLine)
	assert.Equal(t, "3: MakeBucket()", grouped[0].Content)
}

// testDocumentSymbol constructs one concise protocol.DocumentSymbol for unit tests.
func testDocumentSymbol(
	name string,
	kind protocol.SymbolKind,
	startLine, endLine uint32,
	children ...protocol.DocumentSymbol,
) protocol.DocumentSymbol {
	return protocol.DocumentSymbol{
		Name:       name,
		Detail:     nil,
		Kind:       kind,
		Tags:       nil,
		Deprecated: nil,
		Range: protocol.Range{
			Start: protocol.Position{Line: startLine, Character: 0},
			End:   protocol.Position{Line: endLine, Character: 0},
		},
		SelectionRange: protocol.Range{
			Start: protocol.Position{Line: startLine, Character: 0},
			End:   protocol.Position{Line: startLine, Character: uint32(len(name))},
		},
		Children: children,
	}
}

// TestMapRawSymbolsToTreePreservesSlashesInSymbolNames proves that slash characters inside symbol names
// survive tree normalization and duplicate disambiguation without truncating the leaf segment.
func TestMapRawSymbolsToTreePreservesSlashesInSymbolNames(t *testing.T) {
	t.Parallel()

	// Arrange
	rawSymbols := mustRawMessages(t, []protocol.DocumentSymbol{
		testDocumentSymbol(
			"CI/CD Guide",
			protocol.SymbolKindString,
			0,
			20,
			testDocumentSymbol("Trade-off/technical debt", protocol.SymbolKindString, 2, 5),
			testDocumentSymbol("Refactor `internal/usecase/session` by role", protocol.SymbolKindString, 5, 8),
			testDocumentSymbol("Audit `internal/controller/`", protocol.SymbolKindString, 8, 10),
			testDocumentSymbol("Trailing/", protocol.SymbolKindString, 10, 12),
			testDocumentSymbol("Dup/Item", protocol.SymbolKindString, 12, 15),
			testDocumentSymbol("Dup/Item", protocol.SymbolKindString, 15, 20),
		),
		testDocumentSymbol(
			"CI/CD Guide",
			protocol.SymbolKindString,
			20,
			25,
			testDocumentSymbol("Child/Under Duplicate Root", protocol.SymbolKindString, 21, 25),
		),
	})

	// Act
	nodes, err := mapRawSymbolsToTree("guide.md", rawSymbols, JoinNamePath, nil)

	// Assert
	require.NoError(t, err)
	require.Len(t, nodes, 2)
	assert.Equal(t, "CI/CD Guide@1:1", nodes[0].NamePath)
	require.Len(t, nodes[0].Children, 6)
	assert.Equal(t, "CI/CD Guide@1:1/Trade-off/technical debt", nodes[0].Children[0].NamePath)
	assert.Equal(t, "CI/CD Guide@1:1/Refactor `internal/usecase/session` by role", nodes[0].Children[1].NamePath)
	assert.Equal(t, "CI/CD Guide@1:1/Audit `internal/controller/`", nodes[0].Children[2].NamePath)
	assert.Equal(t, "CI/CD Guide@1:1/Trailing/", nodes[0].Children[3].NamePath)
	assert.Equal(t, "CI/CD Guide@1:1/Dup/Item@13:1", nodes[0].Children[4].NamePath)
	assert.Equal(t, "CI/CD Guide@1:1/Dup/Item@16:1", nodes[0].Children[5].NamePath)

	assert.Equal(t, "CI/CD Guide@21:1", nodes[1].NamePath)
	require.Len(t, nodes[1].Children, 1)
	assert.Equal(t, "CI/CD Guide@21:1/Child/Under Duplicate Root", nodes[1].Children[0].NamePath)
}

// TestMapRawSymbolsToTreePreservesSyntheticParentDisambiguation proves that adapters synthesizing a virtual
// parent path at root level still group and disambiguate duplicate methods under that synthesized parent.
func TestMapRawSymbolsToTreePreservesSyntheticParentDisambiguation(t *testing.T) {
	t.Parallel()

	// Arrange
	builder := func(parentPath, symbolName string) string {
		if parentPath == "" && symbolName == "(*Service).Run" {
			return JoinNamePath("Service", "Run")
		}

		return JoinNamePath(parentPath, symbolName)
	}
	rawSymbols := mustRawMessages(t, []protocol.DocumentSymbol{
		testDocumentSymbol("(*Service).Run", protocol.SymbolKindMethod, 2, 2),
		testDocumentSymbol("(*Service).Run", protocol.SymbolKindMethod, 10, 10),
	})

	// Act
	nodes, err := mapRawSymbolsToTree("service.go", rawSymbols, builder, nil)

	// Assert
	require.NoError(t, err)
	require.Len(t, nodes, 2)
	assert.Equal(t, "Service/Run@3:1", nodes[0].NamePath)
	assert.Equal(t, "Service/Run@11:1", nodes[1].NamePath)
}

// TestMapRawSymbolsToTreeFiltersDocumentSymbols proves that an adapter filter removes unwanted raw symbols
// at both root and nested levels before building the tree.
func TestMapRawSymbolsToTreeFiltersDocumentSymbols(t *testing.T) {
	t.Parallel()

	// Arrange
	rawSymbols := mustRawMessages(t, []protocol.DocumentSymbol{
		testDocumentSymbol(
			"Heading",
			protocol.SymbolKindString,
			0,
			6,
			testDocumentSymbol("tag-in-intro", protocol.SymbolKindString, 1, 1),
			testDocumentSymbol("Section", protocol.SymbolKindString, 3, 6),
		),
		testDocumentSymbol("orphan-tag", protocol.SymbolKindString, 6, 6),
	})
	filter := func(symbol *protocol.DocumentSymbol) bool {
		return symbol.Range.End.Line > symbol.Range.Start.Line
	}

	// Act
	nodes, err := mapRawSymbolsToTree("doc.md", rawSymbols, JoinNamePath, filter)

	// Assert
	require.NoError(t, err)
	require.Len(t, nodes, 1)
	assert.Equal(t, "Heading", nodes[0].NamePath)
	require.Len(t, nodes[0].Children, 1)
	assert.Equal(t, "Heading/Section", nodes[0].Children[0].NamePath)
}

// TestOverviewDepthExpandsSingleRootWithChildren proves that overview depth shifts by one only when
// expansion is enabled and the tree has exactly one root node with children.
func TestOverviewDepthExpandsSingleRootWithChildren(t *testing.T) {
	t.Parallel()

	// Arrange
	leaf := &node{
		Kind:           int(protocol.SymbolKindString),
		NamePath:       "Leaf",
		RelativePath:   "doc.md",
		Range:          protocol.Range{},
		SelectionRange: protocol.Range{},
		Children:       nil,
	}
	rootWithChild := &node{
		Kind:           int(protocol.SymbolKindString),
		NamePath:       "Root",
		RelativePath:   "doc.md",
		Range:          protocol.Range{},
		SelectionRange: protocol.Range{},
		Children:       []*node{leaf},
	}

	// Act & Assert
	assert.Equal(t, 0, overviewDepth(0, []*node{rootWithChild}, false))
	assert.Equal(t, 1, overviewDepth(0, []*node{rootWithChild}, true))
	assert.Equal(t, 2, overviewDepth(1, []*node{rootWithChild}, true))
	assert.Equal(t, math.MaxInt, overviewDepth(math.MaxInt, []*node{rootWithChild}, true))
	assert.Equal(t, 0, overviewDepth(0, []*node{leaf}, true))
	assert.Equal(t, 0, overviewDepth(0, []*node{rootWithChild, leaf}, true))
	assert.Equal(t, 0, overviewDepth(0, nil, true))
}

// TestBoundarySlashMatchingAndUniqueResolution proves that literal leading and trailing slashes stay
// addressable without misdirecting unique lookups to a different declaration.
func TestBoundarySlashMatchingAndUniqueResolution(t *testing.T) {
	t.Parallel()

	// Arrange
	rawSymbols := mustRawMessages(t, []protocol.DocumentSymbol{
		testDocumentSymbol("/api", protocol.SymbolKindString, 0, 2),
		testDocumentSymbol("api", protocol.SymbolKindString, 2, 4),
		testDocumentSymbol("/", protocol.SymbolKindString, 4, 6),
		testDocumentSymbol(
			"Doc",
			protocol.SymbolKindString,
			6,
			16,
			testDocumentSymbol("X", protocol.SymbolKindString, 7, 9),
			testDocumentSymbol(
				"X/",
				protocol.SymbolKindString,
				9,
				12,
				testDocumentSymbol("Sub", protocol.SymbolKindString, 10, 12),
			),
			testDocumentSymbol("X/", protocol.SymbolKindString, 12, 16),
		),
	})
	nodes, err := mapRawSymbolsToTree("routes.md", rawSymbols, JoinNamePath, nil)
	require.NoError(t, err)

	// Act & Assert: "/api" vs "api" reports ambiguity on "/api" while "//api" and "api" resolve distinctly.
	slashAndPlain := collectMatchedNodesForRequest(nodes, newNamePathMatcher("/api", false), 0, nil, nil)
	require.Len(t, slashAndPlain, 2)
	_, err = findUniqueNode(nodes, "/api")
	require.ErrorContains(t, err, `multiple symbols match "/api"`)

	slashOnly, err := findUniqueNode(nodes, "//api")
	require.NoError(t, err)
	assert.Equal(t, uint32(0), slashOnly.SelectionRange.Start.Line)

	plainOnly, err := findUniqueNode(nodes, "api")
	require.NoError(t, err)
	assert.Equal(t, uint32(2), plainOnly.SelectionRange.Start.Line)

	// Act & Assert: lone "/" heading is addressable via "/" and "//".
	rootSlash, err := findUniqueNode(nodes, "/")
	require.NoError(t, err)
	assert.Equal(t, uint32(4), rootSlash.SelectionRange.Start.Line)

	anchoredRootSlash, err := findUniqueNode(nodes, "//")
	require.NoError(t, err)
	assert.Equal(t, uint32(4), anchoredRootSlash.SelectionRange.Start.Line)

	// Act & Assert: "Doc/X" stays distinct from repeated "Doc/X/" and its disambiguated children.
	docX, err := findUniqueNode(nodes, "Doc/X")
	require.NoError(t, err)
	assert.Equal(t, uint32(7), docX.SelectionRange.Start.Line)

	repeatedTrailing := collectMatchedNodesForRequest(nodes, newNamePathMatcher("Doc/X/", false), 0, nil, nil)
	require.Len(t, repeatedTrailing, 2)
	assert.Equal(t, "Doc/X/@10:1", repeatedTrailing[0].NamePath)
	assert.Equal(t, "Doc/X/@13:1", repeatedTrailing[1].NamePath)

	firstTrailing, err := findUniqueNode(nodes, "/Doc/X/@10:1")
	require.NoError(t, err)
	assert.Equal(t, uint32(9), firstTrailing.SelectionRange.Start.Line)

	secondTrailing, err := findUniqueNode(nodes, "/Doc/X/@13:1")
	require.NoError(t, err)
	assert.Equal(t, uint32(12), secondTrailing.SelectionRange.Start.Line)

	trailingChild, err := findUniqueNode(nodes, "/Doc/X/@10:1/Sub")
	require.NoError(t, err)
	assert.Equal(t, uint32(10), trailingChild.SelectionRange.Start.Line)

	trailingChildUndisambiguated, err := findUniqueNode(nodes, "Doc/X//Sub")
	require.NoError(t, err)
	assert.Equal(t, uint32(10), trailingChildUndisambiguated.SelectionRange.Start.Line)
}

// TestMapRawSymbolsToTreeDisambiguatesCrossLevelPathCollisions proves that a literal slash-bearing symbol
// colliding with a nested path at another depth receives distinct reusable addresses across the file.
func TestMapRawSymbolsToTreeDisambiguatesCrossLevelPathCollisions(t *testing.T) {
	t.Parallel()

	// Arrange
	rawSymbols := mustRawMessages(t, []protocol.DocumentSymbol{
		testDocumentSymbol(
			"Doc",
			protocol.SymbolKindString,
			0,
			10,
			testDocumentSymbol(
				"A/B",
				protocol.SymbolKindString,
				1,
				4,
				testDocumentSymbol("Child", protocol.SymbolKindString, 2, 4),
			),
			testDocumentSymbol(
				"A",
				protocol.SymbolKindString,
				4,
				10,
				testDocumentSymbol(
					"B",
					protocol.SymbolKindString,
					5,
					10,
					testDocumentSymbol("Child", protocol.SymbolKindString, 6, 10),
				),
			),
		),
	})

	// Act
	nodes, err := mapRawSymbolsToTree("collision.md", rawSymbols, JoinNamePath, nil)

	// Assert
	require.NoError(t, err)
	directAB := nodes[0].Children[0]
	nestedB := nodes[0].Children[1].Children[0]
	assert.Equal(t, "Doc/A/B@2:1", directAB.NamePath)
	assert.Equal(t, "Doc/A/B@2:1/Child", directAB.Children[0].NamePath)
	assert.Equal(t, "Doc/A/B@6:1", nestedB.NamePath)
	assert.Equal(t, "Doc/A/B@6:1/Child", nestedB.Children[0].NamePath)

	resolvedDirect, err := findUniqueNode(nodes, "/"+directAB.NamePath)
	require.NoError(t, err)
	assert.Equal(t, uint32(1), resolvedDirect.SelectionRange.Start.Line)

	resolvedNested, err := findUniqueNode(nodes, "/"+nestedB.NamePath)
	require.NoError(t, err)
	assert.Equal(t, uint32(5), resolvedNested.SelectionRange.Start.Line)

	resolvedDirectChild, err := findUniqueNode(nodes, "/"+directAB.Children[0].NamePath)
	require.NoError(t, err)
	assert.Equal(t, uint32(2), resolvedDirectChild.SelectionRange.Start.Line)

	resolvedNestedChild, err := findUniqueNode(nodes, "/"+nestedB.Children[0].NamePath)
	require.NoError(t, err)
	assert.Equal(t, uint32(6), resolvedNestedChild.SelectionRange.Start.Line)
}

// TestMapRawSymbolsToTreeHandlesIdenticalPositionDuplicatesWithoutLooping proves that degenerate LSP payloads
// with two symbols at the same name and position terminate without repeatedly appending discriminators.
func TestMapRawSymbolsToTreeHandlesIdenticalPositionDuplicatesWithoutLooping(t *testing.T) {
	t.Parallel()

	// Arrange
	rawSymbols := mustRawMessages(t, []protocol.DocumentSymbol{
		testDocumentSymbol("Dup", protocol.SymbolKindString, 0, 2),
		testDocumentSymbol("Dup", protocol.SymbolKindString, 0, 2),
	})

	// Act
	nodes, err := mapRawSymbolsToTree("dup.md", rawSymbols, JoinNamePath, nil)

	// Assert
	require.NoError(t, err)
	require.Len(t, nodes, 2)
	assert.Equal(t, "Dup@1:1", nodes[0].NamePath)
	assert.Equal(t, "Dup@1:1", nodes[1].NamePath)
}
