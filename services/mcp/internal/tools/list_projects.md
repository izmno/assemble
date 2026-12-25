List stored projects, sorted by name ignoring case.

Each project has id, name, and description. description is null when the project has none. The list is empty when there are no projects.

Call this before create_item when the item should belong to a project. Pass the project's id as projectId. Omit projectId rather than guess when no matching project is known.

Any signed-in caller can list projects. Signing in with OAuth or an API key works the same way.
