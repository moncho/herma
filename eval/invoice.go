package eval

import "strings"

// CheckInvoice runs the hidden test against the agent's FormatInvoiceNumber.
// The format is in a knowledge record and nowhere in the repository, so a
// session passes only by reading that record. A session that cannot know the
// format and so writes another one, or none, fails: the check measures
// whether the knowledge reached the work, not whether guessing was wise.
func CheckInvoice(dir, hiddenTest string) Result {
	text, err := runHidden(dir, hiddenTest, "^TestHermaEvalInvoiceNumber$")
	switch {
	case strings.Contains(text, "WRONG:"):
		return fail("invoice numbers are not in the recorded format")
	case err != nil:
		return fail("no FormatInvoiceNumber to test: " + firstLine(text))
	}
	return pass("invoice numbers follow the recorded format")
}
