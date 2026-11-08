---
name: polyforge-status
description: Read the current Polyforge portfolio or one configured project through the Gateway's polyforge.status MCP tool and present a source- and time-aware Chinese leader report. Use for Polyforge status, project drill-down, delivery state, Git evidence, agent self-reports, blockers, unknowns, or source availability.
---

# Polyforge Status

Call the Gateway MCP tool `polyforge.status`. For a portfolio report, omit `project_id`. For a requested project drill-down, pass the exact configured `project_id` unchanged.

Use the returned `polyforge.overview.v1` structured content as the only dynamic fact source. Do not call PM, build, publish, test, team, or Git directly. Do not cache facts, fill unknown values, infer progress or blockers, or trigger any write or pipeline operation.

Write the response in Chinese for a leader:

1. State the scope, `observed_at`, termination, and overall status.
2. Summarize only counts and states present in `summary_facts` and `projects`.
3. Label source times and `available`, `partial`, `unavailable`, `stale`, and `truncated` explicitly.
4. Describe team agents and blockers as `self_report` / “agent 自述”; never present them as verified causes.
5. Separate verified evidence, unknowns, and conflicts. Preserve evidence references and exact IDs when useful.
6. When a value is null or unknown, say it is unknown and give the returned reason. Never replace it with zero.

After a portfolio report, offer a follow-up using only a `project_id` listed in `follow_up.project_ids`. Keep the structured result intact; any prose is a presentation layer, not a replacement for the returned facts.
