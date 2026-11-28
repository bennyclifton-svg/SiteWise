package reports

// RequestWords are the words a firm reads for the request it answers (F61):
// a consultant's request for proposal is answered with a proposal, a
// request for tender with a tender. The invitation, the addenda, the
// close-out letters, the clarification and the firm's link page all take
// their words from here, so an RFP never reads as a tender.
type RequestWords struct {
	// One is "tender" or "proposal"; Many "Tenders" or "Proposals".
	One, Many string
	// Request is what the firm was invited to: "tender" or "request for
	// proposal" ("Addendum 1 to the request for proposal for Structural").
	Request string
	// Firm is who answers: "tenderer" or "invited firm".
	Firm string
	// Invite heads the invitation's subject; Invited opens its body.
	Invite, Invited string
	// Again ends the unsuccessful notice: "to tender again".
	Again string
	// Documents are what an addendum forms part of.
	Documents string
	// Decided is the link page's line after award.
	Decided string
}

// WordsFor is the words for a request's kind: "rfp" is a proposal, anything
// else (an RFT, or no request) a tender.
func WordsFor(request string) RequestWords {
	if request == "rfp" {
		return RequestWords{One: "proposal", Many: "Proposals", Request: "request for proposal", Firm: "invited firm",
			Invite: "Invitation to submit a proposal", Invited: "You are invited to submit a proposal for",
			Again: "to submit a proposal again", Documents: "request for proposal documents",
			Decided: "This request for proposal has been decided."}
	}
	return RequestWords{One: "tender", Many: "Tenders", Request: "tender", Firm: "tenderer",
		Invite: "Invitation to tender", Invited: "You are invited to tender for",
		Again: "to tender again", Documents: "tender documents",
		Decided: "This tender has been decided."}
}

// InvitationSubject is "Invitation to tender: Main Works".
func (w RequestWords) InvitationSubject(pkg string) string { return w.Invite + ": " + pkg }

// YoursSubject is a close-out letter's subject, the same for the
// successful firm and the rest: "Your tender for Main Works".
func (w RequestWords) YoursSubject(pkg string) string { return "Your " + w.One + " for " + pkg }
