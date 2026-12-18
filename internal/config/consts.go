//nolint:lll // ok for tool descriptions
package config

const (
	toolGetSymbolsOverviewDesc = `For unfamiliar files in supported languages, start with this tool before reading the file: it maps the file's symbols and line ranges without reading the whole file, letting you jump straight to relevant logic via 'find_symbol' or line ranges.
Skip when the target is already known or the file must be read in full.`

	toolFindSymbolDesc = `For supported languages, prefer this tool over text search when locating declarations or tracing business logic across code: it returns exact definitions and line ranges without noise from comments, strings, or unrelated names (use text search for non-symbol text or when results are empty or partial).
Keep 'include_body' and 'include_info' off while navigating for compact responses; enable only when you need the body or signature/docs.`

	toolFindReferencesDesc = `For supported languages, prefer this tool over text search when tracing business logic, call chains, and dependencies, and before edits that change a symbol's name, signature, or external contract: LSP finds real semantic usages across files, interfaces, and aliases where text search misses or misidentifies links (skip for internal edits that cannot affect callers).
Excludes the declaration itself; 'incomplete' or 'warnings' means results may be partial.`

	// sharedToolRules ends each tool description, because each tool returns 1-based ranges and supports the same languages.
	sharedToolRules = `
Ranges are 1-based inclusive ('start-end' or 'start').
Languages: Go, TypeScript/JavaScript, Python, Rust, C/C++, PHP, Markdown. Only these formats are supported; for other formats or on errors, use file read or text search directly.`
)
