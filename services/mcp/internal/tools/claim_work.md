Reserve an item for 30 minutes so nobody else works on it.

You choose the role: builder or inspector. How the user signed in does not choose the role.

Pass agent to claim as a named agent. Omit agent, or send null, to claim with no agent. An unknown or empty agent name is invalid_request.

Claiming the same role again as the same agent, or again with no agent when the claim has none, renews the 30 minute lease. The result is the claim the board recorded: who holds it, agent as {"id","name"} or null, the role, and when it ends.

A builder may claim an Inbox item. Claiming an Inbox item reserves it for the first station of its project's line, or the first line when the item has no project or its project has no line of its own. The item stays in the Inbox until its first artifact is submitted. An inspector cannot claim an Inbox item: that is not_claimable. no_stations is returned when that line has no stations, and nothing is claimed.

Another user's active claim, your own claim in the other role, or a claim held as a different agent, is already_claimed. An item with no work for that role is not_claimable.
