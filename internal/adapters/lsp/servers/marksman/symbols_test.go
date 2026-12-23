package lspmarksman

import (
	"testing"

	"github.com/stretchr/testify/require"
	"go.lsp.dev/protocol"
)

// TestLanguageIDForExtension keeps the didOpen language identifier stable for both Markdown extensions.
func TestLanguageIDForExtension(t *testing.T) {
	t.Parallel()

	testCases := []struct {
		name     string
		input    string
		expected string
	}{
		{name: "md extension", input: ".md", expected: markdownLanguageID},
		{name: "markdown extension", input: ".markdown", expected: markdownLanguageID},
		{name: "unknown extension defaults to markdown", input: ".txt", expected: markdownLanguageID},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			require.Equal(t, testCase.expected, languageIDForExtension(testCase.input))
		})
	}
}

// TestIsMarkdownHeadingSymbol proves that Marksman inline #tag leaves are excluded while headings stay.
func TestIsMarkdownHeadingSymbol(t *testing.T) {
	t.Parallel()

	// Arrange
	testCases := []struct {
		name     string
		symbol   *protocol.DocumentSymbol
		expected bool
	}{
		{
			name:     "nil symbol",
			symbol:   nil,
			expected: false,
		},
		{
			name: "inline tag leaf",
			symbol: &protocol.DocumentSymbol{
				Name:       "mytag",
				Detail:     nil,
				Kind:       protocol.SymbolKindString,
				Tags:       nil,
				Deprecated: nil,
				Range: protocol.Range{
					Start: protocol.Position{Line: 4, Character: 10},
					End:   protocol.Position{Line: 4, Character: 16},
				},
				SelectionRange: protocol.Range{
					Start: protocol.Position{Line: 4, Character: 10},
					End:   protocol.Position{Line: 4, Character: 16},
				},
				Children: nil,
			},
			expected: false,
		},
		{
			name: "single line EOF heading",
			symbol: &protocol.DocumentSymbol{
				Name:       "Last Heading",
				Detail:     nil,
				Kind:       protocol.SymbolKindString,
				Tags:       nil,
				Deprecated: nil,
				Range: protocol.Range{
					Start: protocol.Position{Line: 10, Character: 0},
					End:   protocol.Position{Line: 11, Character: 0},
				},
				SelectionRange: protocol.Range{
					Start: protocol.Position{Line: 10, Character: 0},
					End:   protocol.Position{Line: 10, Character: 15},
				},
				Children: nil,
			},
			expected: true,
		},
		{
			name: "setext heading",
			symbol: &protocol.DocumentSymbol{
				Name:       "Setext\n------",
				Detail:     nil,
				Kind:       protocol.SymbolKindString,
				Tags:       nil,
				Deprecated: nil,
				Range: protocol.Range{
					Start: protocol.Position{Line: 2, Character: 0},
					End:   protocol.Position{Line: 5, Character: 0},
				},
				SelectionRange: protocol.Range{
					Start: protocol.Position{Line: 2, Character: 0},
					End:   protocol.Position{Line: 3, Character: 6},
				},
				Children: nil,
			},
			expected: true,
		},
		{
			name: "parent symbol with children",
			symbol: &protocol.DocumentSymbol{
				Name:       "Root",
				Detail:     nil,
				Kind:       protocol.SymbolKindString,
				Tags:       nil,
				Deprecated: nil,
				Range:      protocol.Range{},
				SelectionRange: protocol.Range{
					Start: protocol.Position{Line: 0, Character: 0},
					End:   protocol.Position{Line: 0, Character: 6},
				},
				Children: []protocol.DocumentSymbol{{
					Name:           "Child",
					Detail:         nil,
					Kind:           protocol.SymbolKindString,
					Tags:           nil,
					Deprecated:     nil,
					Range:          protocol.Range{},
					SelectionRange: protocol.Range{},
					Children:       nil,
				}},
			},
			expected: true,
		},
	}

	// Act & Assert
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			require.Equal(t, testCase.expected, isMarkdownHeadingSymbol(testCase.symbol))
		})
	}
}
