Post a comment, a question, or an answer to the item's conversation at its current station.

A question waits for a human to answer. An answer needs replyTo, the id of a question, and joins that question's station.

The message is from the signed-in user in the role of the caller's active claim on the item, else builder. To post as inspector, claim the item as inspector first with claim_work. The role does not depend on how the user signed in.

The result is the stored message. Errors are invalid_request and not_found, and unavailable when the board is down.
