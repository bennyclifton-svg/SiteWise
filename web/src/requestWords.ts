/**
 * The words a firm reads for the request it answers (F61): a consultant's
 * RFP is answered with a proposal, an RFT with a tender. The same words as
 * Go's reports.WordsFor (internal/reports/request_words.go), which words
 * the emails; this is for what the browser writes itself: the firm's link
 * page and the clarification Send opens with.
 */
export interface RequestWords {
  /** "tender" or "proposal"; many: "Tenders" or "Proposals". */
  one: string; many: string;
  /** What the firm was invited to: "tender" or "request for proposal". */
  request: string;
  /** Who answers: "tenderer" or "invited firm". */
  firm: string;
  /** What an addendum forms part of. */
  documents: string;
  /** The link page's line after award. */
  decided: string;
}

export function requestWords(kind?: string): RequestWords {
  if (kind === "rfp") {
    return { one: "proposal", many: "Proposals", request: "request for proposal", firm: "invited firm",
      documents: "request for proposal documents", decided: "This request for proposal has been decided." };
  }
  return { one: "tender", many: "Tenders", request: "tender", firm: "tenderer",
    documents: "tender documents", decided: "This tender has been decided." };
}
