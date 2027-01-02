List stored projects, sorted by name ignoring case.

Each project has id, name, and description. description is null when the project has none. The list is empty when there are no projects.

Before create_item, call this to find the project id and pass it as projectId, asking the user if no project fits or more than one could, and omitting projectId only when the user wants no project or there are no projects.

Any signed-in caller can list projects. Signing in with OAuth or an API key works the same way.
