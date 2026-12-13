Decide on an item that is awaiting review, the way a reviewer does in the browser.

approve moves the item to the next station, or finishes it at the last station. request_changes asks the builder to change the artifact and needs a comment. send_back returns the item to an earlier station and needs a comment and targetStationId. The target is an earlier station allowed by the station's send-back rule. list_work and get_item show the stations and the rule.

The decision is made as the signed-in user.

Errors are invalid_request, not_found, not_reviewable, open_questions, inspection_blocking, and send_back_not_allowed, and unavailable when the board is down.
