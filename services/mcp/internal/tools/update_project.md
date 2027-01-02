Change a project's name, description, rules, or a combination of those.

Pass projectId from list_projects. At least one of name, description, or rules is required. Omitted fields stay as they are.

Name is trimmed, 1 to 64 characters. A name another project has, ignoring case, is name_taken.

Description replaces the current description. "" or null removes it. Omit it to keep the current value. At most 500 characters.

rules replaces the whole text, at most 10,000 characters. New rules replace the whole text, so read the current rules with get_project first and keep what should stay. Rules are changed only when the user asks. Send rulesRevision from get_project with rules. "" removes the rules. Omit rules to keep them.

The result is id, name, description, rules, and rulesRevision after the change.

Any signed-in caller can change a project.

Errors: invalid_request, not_found, name_taken, stale_revision, unavailable.
