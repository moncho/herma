// Package billing prepares customer invoices.
package billing

// Invoice is one invoice sent to a customer. Seq is its position in the
// company-wide sequence, starting at 1.
type Invoice struct {
	Seq      int
	Customer string
	Cents    int64
}
