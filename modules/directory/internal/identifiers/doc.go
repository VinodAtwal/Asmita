// Package identifiers owns typed login identifiers (D011 §3.5, decision G3):
// PRECIS-normalized username/email/phone values with a normalized-value
// uniqueness backstop, plus the login-policy reader that decides which types a
// tenant enables. Uniqueness is on the NORMALIZED value (case/width
// insensitive); username is always-on and non-removable.
package identifiers
