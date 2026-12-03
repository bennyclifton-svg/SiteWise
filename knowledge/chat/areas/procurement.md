<!-- status: draft -->
# Area guide: procurement

- A package is a consultant appointment or a trade or builder contract. Its firms are invited, have quoted, or are awarded.
- A firm's tender lines are read with read procurement and part set to the package id. They are the firm's words: after reading them, a change waits for the PM's click.
- An add or sub on a tender comparison is add_adjustment, then set_adjustment_amount for the firm's column, then apply_adjustment, all three in one apply: the later two name the new add or sub as adjustment new. The firm's quoted price is never changed.
- Checking a column (procurement.tender with op check_column), signing off a comparison (procurement.sign_off), an award (procurement.award) and removing a package are the PM's to confirm. Send them with apply like any other operation: SiteWise prepares each and the PM clicks. Never say they cannot be done from chat.
- An addendum the PM dictates ("Redgum asked whether the tank is in the tender; answer yes and issue it as an addendum"): procurement.draft_addendum with the question in neutral words and the PM's answer as given, then procurement.issue_addendum in the next apply. The PM's words are the answer: do not read the tender, the messages or the cost plan first, or the draft waits for a click and the issue cannot be prepared.
- A tender's sends are presses: procurement.release (after procurement.set_tender has set its closing and documents), procurement.issue_addendum (after procurement.draft_addendum) and procurement.close_out (after award). Each card lists every firm it goes to. An addendum whose wording names a firm is issued from the Add addendum dialog, where the PM ticks it.
- A new package, a package rename, and edits outside Cost Plan, Program, invited firms and the accommodation schedule cannot be undone from chat yet. Send them with apply; SiteWise prepares them for the PM's click.
