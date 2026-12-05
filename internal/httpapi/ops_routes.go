package httpapi

// Every write route has exactly one home: an operation (ops_*.go), this
// file's noOperation with the reason chat will never do it, or
// pendingOperation with the area whose operation is not written yet.
// TestWriteRoutesHaveOperations fails when a new write route has none.

// noOperation: route to the reason it is not an operation.
//
// The nine routes that start a Jev read (or the tender pass) left this map
// on 18 November 2026: chat prepares each as a card and the PM's click
// queues the read (ops_reads.go). Each handler only queues; none reads while the PM waits.
//
// The routes that send, release, issue, respond or lodge left it on 2
// December 2026: each is a press (ops_press.go), always a card that shows
// exactly what goes, confirmed by the PM's click or "send it".
var noOperation = map[string]string{
	"POST /projects/{id}/chat":      "the chat route itself",
	"POST /chat":                    "the Projects page's chat strip; Go answers it (the brief, open a project, a hand-off to the project's chat) and changes nothing",
	"POST /projects/{id}/chat/warm": "warms the model's cache; changes nothing",
	"PATCH /projects/{id}/chat/conversations/{conversation}":  "naming one of your own chats in the left nav; chat does not rename itself",
	"DELETE /projects/{id}/chat/conversations/{conversation}": "deleting one of your own chats from the left nav; chat never deletes a chat",
	"POST /projects/{id}/chat/prepared/{prepared}/apply":      "the PM's click on a prepared chat change; it applies operations",
	"POST /projects/{id}/chat/prepared/{prepared}/dismiss":    "the PM's click dismissing a prepared chat change",
	"POST /projects/{id}/chat/plans/{turn}/apply":             "the PM's one press on a plan card; it presses each prepared change in turn",
	"POST /projects/{id}/chat/plans/{turn}/dismiss":           "the PM's click dismissing a plan card's waiting changes",
	"DELETE /projects/{id}":                                   "deleting or archiving a project is never done from chat",
	"POST /projects/{id}/delivery/{item}/variation":           "puts a variation claim on the Cost Plan through the variation add; chat adds one with variations.add",
	"POST /projects/{id}/delivery/{item}/approve":             "recording the principal's approval is an owner's press, never chat's",
	"DELETE /session":                                              "signing in, signing up and passwords are never done from chat",
	"POST /admin/accounts/{org}/suspend":                           "SiteWise's own administration is never done from chat",
	"POST /admin/accounts/{org}/reactivate":                        "SiteWise's own administration is never done from chat",
	"PUT /admin/accounts/{org}/plan":                               "SiteWise's own administration is never done from chat",
	"POST /admin/accounts/{org}/users/{user}/reset":                "SiteWise's own administration is never done from chat",
	"POST /admin/accounts/{org}/users/{user}/verify-mail":          "SiteWise's own administration is never done from chat",
	"POST /admin/accounts/{org}/users/{user}/verified":             "SiteWise's own administration is never done from chat",
	"POST /admin/accounts/{org}/users/{user}/signout":              "SiteWise's own administration is never done from chat",
	"PUT /admin/accounts/{org}/users/{user}/email":                 "SiteWise's own administration is never done from chat",
	"DELETE /team/invites/{id}":                                    "team and invitations are never done from chat",
	"DELETE /team/members/{id}":                                    "team and invitations are never done from chat",
	"PATCH /projects/{id}":                                         "one conversation is one project; creating or renaming a project is done on the Projects page",
	"POST /billing/checkout":                                       "billing is never done from chat",
	"POST /billing/portal":                                         "billing is never done from chat",
	"POST /email/verify":                                           "signing in, signing up and passwords are never done from chat",
	"POST /email/verify/resend":                                    "signing in, signing up and passwords are never done from chat",
	"POST /invites/accept":                                         "signing in, signing up and passwords are never done from chat",
	"POST /password/forgot":                                        "signing in, signing up and passwords are never done from chat",
	"POST /password/reset":                                         "signing in, signing up and passwords are never done from chat",
	"POST /projects":                                               "one conversation is one project; creating or renaming a project is done on the Projects page",
	"POST /projects/{id}/changes/{change}/undo":                    "the undo route itself",
	"POST /projects/{id}/documents/delete":                         "deleting documents cannot be put back; the PM uses the screen (design 4.3)",
	"POST /projects/{id}/files":                                    "a file upload; chat does not receive files",
	"POST /projects/{id}/invoices":                                 "a file upload; chat does not receive files",
	"POST /projects/{id}/ops":                                      "the operations call itself",
	"POST /projects/{id}/procurement/packages/{pkg}/award/preview": "a read that happens to be a POST",
	"POST /projects/{id}/procurement/packages/{pkg}/submissions":   "a file upload; chat does not receive files",
	"POST /projects/{id}/program/import":                           "a file upload; chat does not receive files",
	"POST /projects/{id}/program/redo":                             "Program's own undo and redo; the change card calls them",
	"POST /projects/{id}/program/undo":                             "Program's own undo and redo; the change card calls them",
	"POST /projects/{id}/specifications/imports":                   "a file upload; chat does not receive files",
	"POST /session":                                                "signing in, signing up and passwords are never done from chat",
	"POST /signin":                                                 "signing in, signing up and passwords are never done from chat",
	"POST /signup":                                                 "signing in, signing up and passwords are never done from chat",
	"POST /stripe/webhook":                                         "billing is never done from chat",
	"POST /team/invites":                                           "team and invitations are never done from chat",
	"PUT /account/model":                                           "the org owner switches the model on or off on the Account page, not from chat",
	"PUT /projects/{id}/archived":                                  "deleting or archiving a project is never done from chat",
	"POST /projects/{id}/shares":                                   "a link's token is shown once to whoever presses Create link and must never sit in a card or the chat's record; chat opens Share filled in",
	"POST /guest/session":                                          "a guest opening a link; chat never signs anyone in",
	"POST /party/link":                                             "a person outside the organisation opening an item's link; no chat there",
	"POST /party/link/signin":                                      "asks for a sign-in link to the address an item was sent to; no chat there",
	"POST /party/session":                                          "a person outside the organisation signing in from their link; chat never signs anyone in",
	"POST /party/projects/{id}/items":                              "a party lodging an item on another organisation's project; the party's page has no chat",
	"POST /party/projects/{id}/items/{item}/messages":              "a party's own reply; the party's page has no chat",
	"POST /party/projects/{id}/items/{item}/withdraw":              "a party withdrawing its own item; the party's page has no chat",
	"PUT /projects/{id}/partners":                                  "naming another organisation a partner is an owner's press, never chat's",
	"POST /guest/quote":                                            "a guest's file upload; the guest page has no chat",
	"POST /guest/question":                                         "a firm's question typed on its own link page; the guest page has no chat (the PM's typed query is delivery.add)",
	"POST /mail/inbound":                                           "a provider webhook: Mailgun posts mail here, signed; no session and no chat",
	"POST /mail/inbound/mime":                                      "a provider webhook: Mailgun posts mail here, signed; no session and no chat",
	"POST /projects/{id}/mail/address":                             "rotating the project's address stops replies to earlier sends; the PM does it on the screen (A6)",
}

// pendingOperation: route to its area. Chat says "I can't do that from
// chat yet" for these.
var pendingOperation = map[string]string{
	"DELETE /reports/{r}/settings/{key}":                                            "reports",
	"PATCH /projects/{id}/packages/{pkg}/scope/{scope}":                             "procurement",
	"PATCH /projects/{id}/packages/{pkg}/stages/{stage}":                            "procurement",
	"PATCH /projects/{id}/submissions/{sub}":                                        "procurement",
	"PATCH /sites/{site}":                                                           "profile",
	"POST /projects/{id}/packages":                                                  "procurement",
	"POST /projects/{id}/packages/combine":                                          "procurement",
	"POST /projects/{id}/packages/proposed/accept":                                  "procurement",
	"POST /projects/{id}/packages/{pkg}/scope":                                      "procurement",
	"POST /projects/{id}/packages/{pkg}/stage-sync":                                 "procurement",
	"POST /projects/{id}/packages/{pkg}/stages":                                     "procurement",
	"POST /projects/{id}/packages/{pkg}/uncombine":                                  "procurement",
	"POST /projects/{id}/packages/{pkg}/ungroup":                                    "procurement",
	"POST /projects/{id}/procurement/adopt":                                         "procurement",
	"POST /projects/{id}/procurement/dismiss":                                       "procurement",
	"POST /projects/{id}/procurement/packages/{pkg}/firms":                          "procurement",
	"PUT /projects/{id}/procurement/packages/{pkg}/invitations/{firm}/email":        "procurement",
	"PATCH /projects/{id}/packages/{pkg}/tender/addenda/{rep}":                      "procurement",
	"DELETE /projects/{id}/packages/{pkg}/tender/addenda/{rep}":                     "procurement",
	"POST /projects/{id}/program/prepare":                                           "program",
	"POST /projects/{id}/program/question":                                          "program",
	"POST /projects/{id}/program/update":                                            "program",
	"POST /projects/{id}/submissions/{sub}/alignment":                               "procurement",
	"POST /projects/{id}/works/{wi}/split":                                          "profile",
	"POST /reports/{r}/settings":                                                    "reports",
	"POST /reports/{r}/stage-sync":                                                  "reports",
	"PUT /projects/{id}/procurement/packages/{pkg}/comparison-row":                  "procurement",
	"PUT /projects/{id}/procurement/packages/{pkg}/submissions/{sub}/ratings/{key}": "procurement",
	"PUT /projects/{id}/submissions/{sub}/appointment-row":                          "procurement",
	"PUT /projects/{id}/submissions/{sub}/cells/{key}":                              "procurement",
	"PUT /reports/{r}/facts/{fact}":                                                 "reports",
	"PUT /reports/{r}/settings/{key}":                                               "reports",
}
