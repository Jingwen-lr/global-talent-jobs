// Package model holds the domain types shared by connectors, enrichment and crawl.
package model

import "time"

// ATS identifies an applicant-tracking system.
type ATS string

const (
	Greenhouse ATS = "greenhouse"
	Lever      ATS = "lever"
	Ashby      ATS = "ashby"
)

// Board is one company's job board on one ATS.
type Board struct {
	ID    int64
	ATS   ATS
	Token string
}

// Salary is a pay range as stated by the employer.
type Salary struct {
	Min, Max float64
	Currency string // ISO 4217, e.g. "USD"
	Period   string // "year" | "month" | "hour"
}

// RawJob is a posting as returned by a connector, before enrichment.
type RawJob struct {
	ExternalID     string
	Title          string
	URL            string
	Location       string
	CountryHint    string // ISO-3166 alpha-2 or a country name when the ATS provides one
	WorkModeHint   string // "remote" | "hybrid" | "onsite" | ""
	Description    string // plain text
	PostedAt       *time.Time
	PostedAtSource string // "exact" | "date_only" | "inferred"
	Salary         *Salary
}

// Result is one fetch of one board.
type Result struct {
	Jobs []RawJob
	// Complete is false when the ATS may have truncated the list (pagination cap).
	// A partial snapshot must never close jobs.
	Complete bool
}
