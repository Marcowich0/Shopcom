package shop

// ShippingRule is what a shop itself states about home delivery in Denmark. It is
// the starting point for the rule Marc can edit.
type ShippingRule struct {
	// Fee is for one order, including Danish VAT.
	Fee Money
	// FreeFrom is the order value from which shipping is free, or nil.
	FreeFrom *Money
	// Unconfirmed marks a rule that was not read from the shop itself. Its shipping is
	// shown as an estimate until Marc edits the rule.
	Unconfirmed bool
	// Source is the page that states it, and Checked the day it was read, such as
	// "2026-12-25".
	Source  string
	Checked string
}
