# Fix: removed model directories must disappear from the registry

## Goal
Keep the model list synchronized with configured folders. Models deleted
from disk or left behind after a folder removal or rescan must not remain in
the registry.

## Subtasks
- [x] 1. Reconcile each successfully scanned folder by replacing its registry
      rows with the models currently found on disk.
- [x] 2. Purge rows under a configured folder when that folder is deleted or
      missing, without deleting models in other configured folders.
- [x] 3. Add store/service tests for deleted model directories, deleted folders,
      and folder removal preserving other folders.
- [x] 4. Run Go tests and frontend typecheck/build.
