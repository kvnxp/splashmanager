# Task: Add Engine Badges and Correct Loading State

## Goal
Show each model's file format and selected engine in the model list, and keep the UI in a loading state until the selected engine has actually finished loading the model.

## Subtasks
- [x] 1. Trace model format and engine metadata
      Locate the model list rendering, model metadata types, engine selection precedence, and existing badges.
- [x] 2. Correct loading readiness and progress
      Trace the app/backend state transitions and mlx-serve log timing, then prevent premature ready status and align progress with actual loading milestones.
- [x] 3. Implement model badges
      Add a separate engine badge for splash, mlx-serve, and llama.cpp while preserving the existing format badge.
- [x] 4. Verify the changes
      Add focused tests where appropriate and run frontend/backend typecheck, build, and test commands.
