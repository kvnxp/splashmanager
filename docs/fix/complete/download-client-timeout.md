# Fix: model downloads exceed the metadata timeout

## Goal
Prevent large model files from being canceled by the short provider-metadata timeout while retaining bounded header requests.

## Subtasks
- [x] 1. Use separate HTTP clients for provider metadata and large file bodies.
- [x] 2. Add a regression test for a response body that lasts longer than the metadata timeout.
- [x] 3. Run Go tests and the web build.
