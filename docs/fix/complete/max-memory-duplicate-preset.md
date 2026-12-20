# Fix: Duplicate 32 GB preset in Memory limit (Splash)

## Goal
The Memory limit (Splash) select in Settings → General listed "32 GB" twice
on a 32 GiB Mac: the fixed presets already include 32 GB (34359738368), and
generalSection appends the machine RAM as an extra preset with the same
value (app/src/views/settings.ts:924). Deduplicate by value so each byte
value appears once; the machine-RAM preset only adds an option when its
value is not already present.

## Subtasks
- [x] 1. settings.ts generalSection: when building the max_memory spec,
      append the machine-RAM choice only if no existing choice has the same
      value. Keep Auto/Custom behavior unchanged.
      Files: app/src/views/settings.ts.
- [x] 2. Verify: typecheck + web build pass; move this file to
      docs/fix/complete/.
