This tool lists every line with its id and name.

The first line comes first, then the other lines in the order they were added. isFirst marks the line used by items without a project and by projects for which nobody chose a line. The first line stays first even when its name changes.

The id is used to choose the line of a project.

Any signed-in caller can list lines. Signing in with OAuth or an API key works the same way.

Errors are invalid_request when the arguments are not an empty object, and unavailable when the stations service cannot be reached.
