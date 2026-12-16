package utils

import (
	"regexp"
	"strings"
)

var (
	// Section headings: "Section 2. Information about..."
	sectionHeading = regexp.MustCompile(`(?m)^[ \t]*Section[ \t]+\d+[A-Z]?(?:\.[A-Z0-9]+)*\.?[ \t]+.*$`)

	// Subsection numbering at line start: "1.F.5. "
	subsection = regexp.MustCompile(`(?m)^[ \t]*\d+(?:\.[A-Z0-9]+)+\.[ \t]*`)

	// Legal list markers at line start only: "(a) ", "(b) "
	listMarkers = regexp.MustCompile(`(?m)^[ \t]*\([a-z]\)[ \t]+`)

	// Project Gutenberg artifacts: [Illustration], [Illustration: caption], [Pg 12]
	gutenbergNotes = regexp.MustCompile(`(?i)\[(?:Illustration|Pg|Footnote)[^\]]*\]`)

	// Underscore-style italics: _word_ -> word
	italics = regexp.MustCompile(`_([^_\n]+)_`)

	horizontalSpace  = regexp.MustCompile(`[ \t]+`)
	trailingSpace    = regexp.MustCompile(`(?m)[ \t]+$`)
	beforePunct      = regexp.MustCompile(`[ \t]+([.,;:!?])`)
	repeatedDots     = regexp.MustCompile(`\.{2,}`)
	repeatedPunct    = regexp.MustCompile(`[,;:!?]{2,}`)
	excessiveNewline = regexp.MustCompile(`\n{3,}`)
)

func CleanPassage(content string) string {
	// Normalize line endings and special whitespace
	content = strings.ReplaceAll(content, "\r\n", "\n")
	content = strings.ReplaceAll(content, "\r", "\n")
	content = strings.ReplaceAll(content, "\u00a0", " ")

	// Remove Gutenberg trademark symbol
	content = strings.ReplaceAll(content, "™", "")

	content = sectionHeading.ReplaceAllString(content, "")
	content = subsection.ReplaceAllString(content, "")
	content = listMarkers.ReplaceAllString(content, "")
	content = gutenbergNotes.ReplaceAllString(content, "")
	content = italics.ReplaceAllString(content, "$1")

	// Whitespace cleanup (order matters: collapse, then trim line ends)
	content = horizontalSpace.ReplaceAllString(content, " ")
	content = trailingSpace.ReplaceAllString(content, "")
	content = beforePunct.ReplaceAllString(content, "$1")

	// Normalize periods: ".." -> ".", "...." -> "..." (keeps ellipses)
	content = repeatedDots.ReplaceAllStringFunc(content, func(m string) string {
		if len(m) == 2 {
			return "."
		}
		return "..."
	})

	// Collapse runs of the same mark (",," -> ","), but keep mixed ones like "?!"
	content = repeatedPunct.ReplaceAllStringFunc(content, func(m string) string {
		if strings.Count(m, string(m[0])) == len(m) {
			return m[:1]
		}
		return m
	})

	// Collapse 3+ newlines into a single paragraph break
	content = excessiveNewline.ReplaceAllString(content, "\n\n")

	return strings.TrimSpace(content)
}