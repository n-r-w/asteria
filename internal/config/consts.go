//nolint:lll // ok for tool descriptions
package config

const (
	toolGetSymbolsOverviewDesc = `Returns a file's symbol outline with line ranges without reading the whole file, letting you open only needed symbols ('find_symbol') or line ranges.
Skip when the target is already known or the file must be read in full.`

	toolFindSymbolDesc = `Finds declared symbols with exact line ranges, avoiding text-search noise from comments, strings, and unrelated names. Use text search for non-symbol text or when results are empty or partial.
Keep 'include_body' and 'include_info' off while navigating for compact responses; enable only when you need the body or signature/docs.`

	toolFindReferencesDesc = `Finds semantic usages of a symbol ('file_path' + 'symbol_path') without false text matches or missed aliases, helping verify callers before edits that change a symbol's name, signature, or external contract (skip for internal edits that cannot affect callers).
Excludes the declaration itself; 'incomplete' or 'warnings' means results may be partial.`

	// sharedToolRules ends each tool description, because each tool returns 1-based ranges and supports the same languages.
	sharedToolRules = `
Ranges are 1-based inclusive ('start-end' or 'start').
Languages: Go, TypeScript/JavaScript, Python, Rust, C/C++, PHP, Markdown. Only these formats are supported; for other formats or on errors, use file read or text search directly.`
)
