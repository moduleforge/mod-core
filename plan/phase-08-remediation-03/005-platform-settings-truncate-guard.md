# Reject TRUNCATE On Platform Settings

> **Ephemeral plan document.** This file is ephemeral and will be removed after the implementation is complete. Project documents must be updated or created to capture the context and information contained herein. Link only from other plan documents; do not link to this document from non-plan documents.

## Purpose and scope

This task fixes finding `FLv3`. The work targets the plan branch `plan/identity-model-impl` and lands through the ordinary per-task loop.

## Requirements

1. TRUNCATE platform_settings raises MF005 through a BEFORE TRUNCATE statement-level trigger, either by extending platform_settings_guard (which currently branches on TG_OP = 'DELETE') or with a dedicated function.
2. The platform_settings section comment and model/README.md (if it lists the guards) mention TRUNCATE.

## Validation

1. A new case next to TestPlatformSettingsGuard in api/types/schema_functions_integration_test.go asserts that TRUNCATE fails with MF005 and that the row survives.
2. cd model && make lint and make verify pass; the api/types integration suite passes.

## References

- Finding `FLv3` (type:bug) in this plan's plan/findings.yaml.
