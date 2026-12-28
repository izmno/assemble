Record your inspection of one artifact version.

This does not approve or reject the item. Other inspectors record theirs separately. The result lists every active inspection of that version, oldest first.

Choose kind yourself. Use human when you act in the user's name, and agent when you act in your own right. Pass that kind through unchanged. How the user signed in, with OAuth or an API key, does not choose kind or anything else.

Pass agent with kind agent to inspect as a named agent. Omit agent, or send null, to inspect with no agent. agent with kind human is invalid_request. An unknown or empty agent name is invalid_request. Re-inspecting as a named agent replaces only that agent's earlier inspection, not another agent's inspection.

A findings verdict needs at least one finding. A pass cannot include a major finding. An item that is not open for inspection is not_inspectable. Another user's active inspector claim is already_claimed.
