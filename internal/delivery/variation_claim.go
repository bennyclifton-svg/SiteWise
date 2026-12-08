package delivery

import (
	"encoding/json"
	"fmt"
	"strings"
)

// InstructionDetails is an instruction: recorded, and owed no response.
type InstructionDetails struct {
	// Direction is "in" (received, the default) or "out" (issued by the host).
	Direction  string  `json:"direction,omitempty"`
	Ref        string  `json:"ref"`
	RaisedBy   string  `json:"raised_by"`
	ReceivedOn *string `json:"received_on"`
	Body       string  `json:"body"`
	MessageID  string  `json:"message_id,omitempty"`
	// SentMessageID is the message the item went out on. Go's: set when the
	// PM's Send queues it, never typed.
	SentMessageID string `json:"sent_message_id,omitempty"`
	// Drafted are the fields chat filled in a draft the PM asked for, each
	// with where it came from; each is to check until the PM edits or
	// confirms it.
	Drafted Drafted `json:"drafted,omitempty"`
	// Doubts: the second reader's doubts on drafted fields (Doubts).
	Doubts Doubts `json:"doubts,omitempty"`
}

// Instruction reads an instruction's details; anything else reads as none.
func Instruction(c Content) InstructionDetails {
	var d InstructionDetails
	if c.Kind == KindInstruction {
		_ = json.Unmarshal(c.Details, &d)
	}
	return d
}

func (d InstructionDetails) check() error {
	if err := checkDirection(d.Direction); err != nil {
		return err
	}
	if err := checkDrafts(d.Drafted, d.Doubts); err != nil {
		return err
	}
	if !bounded(d.Ref, 100) || !bounded(d.RaisedBy, 200) || !bounded(d.Body, 8000) || (d.MessageID != "" && !uuidLike(d.MessageID)) {
		return fmt.Errorf("invalid instruction details")
	}
	return checkDates(d.ReceivedOn)
}

// OutcomeApproved decides a variation claim at an amount.
const OutcomeApproved = "approved"

// VariationResult is what a formal response to a variation claim decides.
type VariationResult struct {
	Outcome       string  `json:"outcome"`
	ApprovedCents *int64  `json:"approved_cents"`
	Reasons       string  `json:"reasons"`
	AssessedOn    *string `json:"assessed_on"`
	// Held, ApprovedBy and ApprovedOn are Go's: an approved amount above the
	// project's approval limit waits for the principal's approval, and does
	// not stand until someone with the right to records it.
	Held       bool    `json:"held,omitempty"`
	ApprovedBy string  `json:"approved_by,omitempty"`
	ApprovedOn *string `json:"approved_on,omitempty"`
}

// Decided reports an outcome that assesses the claim and is not waiting on
// the principal.
func (r *VariationResult) Decided() bool {
	return r != nil && !r.Held && (r.Outcome == OutcomeApproved || r.Outcome == OutcomeRejected)
}

// VariationClaimDetails is a claim for a variation as it was lodged: the
// amount and days are the claimant's. It moves nothing in the Cost Plan;
// VariationID is the Cost Plan variation the PM made from it.
type VariationClaimDetails struct {
	Direction    string  `json:"direction,omitempty"`
	Ref          string  `json:"ref"`
	RaisedBy     string  `json:"raised_by"`
	ReceivedOn   *string `json:"received_on"`
	Description  string  `json:"description"`
	ClaimedCents *int64  `json:"claimed_cents"`
	DaysClaimed  *int    `json:"days_claimed"`
	MessageID    string  `json:"message_id,omitempty"`
	// EOTItemID is the EOT claim that carries this claim's time (decision 29).
	EOTItemID string `json:"eot_item_id,omitempty"`
	// VariationID is Go's: set when the PM adds the claim to the Cost Plan.
	VariationID string           `json:"variation_id,omitempty"`
	Result      *VariationResult `json:"result,omitempty"`
	// SentMessageID is the message the item went out on. Go's: set when the
	// PM's Send queues it, never typed.
	SentMessageID string `json:"sent_message_id,omitempty"`
	// Drafted are the fields chat filled in a draft the PM asked for, each
	// with where it came from; each is to check until the PM edits or
	// confirms it.
	Drafted Drafted `json:"drafted,omitempty"`
	// Doubts: the second reader's doubts on drafted fields (Doubts).
	Doubts Doubts `json:"doubts,omitempty"`
}

// VariationClaim reads a variation claim's details; anything else reads as none.
func VariationClaim(c Content) VariationClaimDetails {
	var d VariationClaimDetails
	if c.Kind == KindVariationClaim {
		_ = json.Unmarshal(c.Details, &d)
	}
	return d
}

// MaxCents bounds an amount typed on a claim: a billion dollars.
const MaxCents = 100_000_000_000

func (d VariationClaimDetails) check(status string) error {
	if err := checkDirection(d.Direction); err != nil {
		return err
	}
	if err := checkDrafts(d.Drafted, d.Doubts); err != nil {
		return err
	}
	if !bounded(d.Ref, 100) || !bounded(d.RaisedBy, 200) || !bounded(d.Description, 8000) ||
		(d.MessageID != "" && !uuidLike(d.MessageID)) || (d.EOTItemID != "" && !uuidLike(d.EOTItemID)) || (d.VariationID != "" && !uuidLike(d.VariationID)) {
		return fmt.Errorf("invalid variation claim details")
	}
	if err := checkDates(d.ReceivedOn); err != nil {
		return err
	}
	if d.ClaimedCents != nil && (*d.ClaimedCents < -MaxCents || *d.ClaimedCents > MaxCents) {
		return fmt.Errorf("the amount claimed is out of range")
	}
	if d.DaysClaimed != nil && (*d.DaysClaimed < 0 || *d.DaysClaimed > 3650) {
		return fmt.Errorf("days claimed are 0 to 3650")
	}
	r := d.Result
	if status == "assessed" && (r == nil || (r.Outcome != OutcomeApproved && r.Outcome != OutcomeRejected)) {
		return fmt.Errorf("an assessed claim needs its result: approved at an amount, or rejected")
	}
	if r == nil {
		return nil
	}
	if !bounded(r.Reasons, 8000) || !bounded(r.ApprovedBy, 320) {
		return fmt.Errorf("the reasons are too long")
	}
	if err := checkDates(r.AssessedOn, r.ApprovedOn); err != nil {
		return err
	}
	reasons := strings.TrimSpace(r.Reasons) != ""
	switch r.Outcome {
	case OutcomeApproved:
		if r.ApprovedCents == nil || *r.ApprovedCents < -MaxCents || *r.ApprovedCents > MaxCents {
			return fmt.Errorf("an approved claim needs the amount approved")
		}
		if d.ClaimedCents != nil && *r.ApprovedCents < *d.ClaimedCents && !reasons {
			return fmt.Errorf("a result less than what was claimed needs a reason")
		}
	case OutcomeRejected:
		if r.ApprovedCents != nil && *r.ApprovedCents != 0 {
			return fmt.Errorf("a rejected claim approves no amount")
		}
		if !reasons {
			return fmt.Errorf("a rejected claim needs a reason")
		}
	case OutcomeMoreInfo:
		if r.ApprovedCents != nil {
			return fmt.Errorf("asking for more information approves no amount")
		}
	default:
		return fmt.Errorf("unknown result")
	}
	return nil
}

// HoldVariation applies the approval limit to a claim's result: Go's part
// of the result, whatever the caller sent. An approved amount above the
// limit is held until the principal's approval is recorded; an approval
// already recorded for the same amount is kept. It returns the status the
// claim may have: a held claim is still open.
func HoldVariation(d *VariationClaimDetails, before *VariationResult, limit *int64, status string) string {
	r := d.Result
	if r == nil {
		return status
	}
	r.Held, r.ApprovedBy, r.ApprovedOn = false, "", nil
	if r.Outcome != OutcomeApproved || r.ApprovedCents == nil || limit == nil || *r.ApprovedCents <= *limit {
		return status
	}
	if before != nil && before.ApprovedBy != "" && before.Outcome == OutcomeApproved && before.ApprovedCents != nil && *before.ApprovedCents == *r.ApprovedCents {
		r.ApprovedBy, r.ApprovedOn = before.ApprovedBy, before.ApprovedOn
		return status
	}
	r.Held = true
	if status == "assessed" {
		return "open"
	}
	return status
}
