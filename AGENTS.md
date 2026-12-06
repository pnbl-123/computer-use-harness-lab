# Instructions for AI Agents

These instructions apply to the entire `computer-use-harness-lab` repository. The user's latest direct instructions take precedence when they differ from this document.

## Purpose and Context

- This repository explores how to design and operate Computer Use harnesses through working prototypes. Choose solutions that help the user read, run, modify, and understand the underlying mechanics.
- When starting a new prototype or changing its scope, read the [POC goals and direction](docs/computer-use-harness-poc.md) to preserve the research intent.
- When running, verifying, or changing the current architecture, read the relevant sections of [README.md](README.md), then check the code and `Makefile`. Obtain defaults, dependencies, and commands from the current implementation.
- Future prototypes may use different languages, models, or environments. Choose according to the experiment's goals and explain the reasoning; treat each architecture as provisional.

## Working Process

1. Check Git status and read the relevant code before editing. Preserve the user's existing changes.
2. For work with multiple steps, state a short plan and completion criteria, then proceed within the authorized scope. Resolve routine implementation details autonomously; ask when missing information would change the objective or scope.
3. Make small changes that can be run and observed early. Add complexity only to address a concrete problem.
4. Verify the changes, update affected documentation, and report the outcome with evidence and remaining limitations.

## Readable Code with Few Files

- Apply YAGNI: prefer functions, simple structs, and direct control flow. Interfaces, frameworks, abstraction layers, and extension mechanisms need a concrete use in the current prototype.
- Keep modules and files few enough for the reader to follow the complete flow. Split code when it improves understanding; avoid structures added solely for future production use or scale.
- Use clear English variable and function names consistent with the domain. Reserve short names and abbreviations for small scopes where their meaning is familiar.
- For functions with multiple logical steps, place a short Vietnamese comment block at the beginning of the function body. Number the steps and explain both the action and its purpose. Update the block when the flow changes; helpers with one obvious responsibility do not need lengthy explanations.
- Learn mechanisms and design decisions from open-source projects. Prefer low-level libraries and APIs so the harness logic remains visible in the code.

## Models, Cost, and Subagents

- The current prototype uses Go and OpenRouter. Manage dependencies with Go modules and use the normal Go SDK and caches described in the README. A pure Go prototype does not need `uv`.
- When selecting a model, check current availability, pricing, and capabilities using official sources. Compare multiple providers and assess observation understanding, contract adherence, and the cost of completing the task. Distinguish provider claims from results verified in this project.
- Prefer mocks and fake APIs for checking harness mechanics. When live inference is needed, announce the trial scope, use small step/token limits, run few trials, and inspect usage and cost before expanding. Mark missing cost data as incomplete.
- For substantial work with independent parts, use subagents in parallel, preferring GPT-6 Luna as requested by the user. Assign file ownership to avoid concurrent edits to the same file; the primary agent owns integration and verification.

## Verification and Documentation

- Use the same operating loop for mocks and live models. Predetermined action sequences belong to mocks/tests; live models choose actions from observations.
- Distinguish harness verification from model task completion. Confirm success through the actual environment state; a `done` response or a fake API test does not establish success with a live model.
- Keep enough evidence to review the task, observations, decisions, execution results/errors, subsequent feedback, and termination reason. Step limits, timeouts, and cancellation are part of the operating flow.
- Select checks appropriate to the change from `Makefile`. Documentation/comment changes do not require paid inference; browser actions or operating-loop changes need relevant integration checks.
- The README describes the implemented system, how to run it, and verification evidence. When architecture changes, update both the Mermaid diagram and its explanation. Distinguish the harness from the application/environment it controls.
- Communicate and explain in Vietnamese using concrete, accessible language. State what changed, why, how it was verified, and what remains uncertain. Keep claims within the evidence.

## Git and Local Data

- `main` contains the latest prototype completed and verified within its scope. Develop the next prototype or a substantial experimental direction on a separate branch.
- Use annotated tags `poc-01`, `poc-02`, ... to preserve completed prototypes. Keep existing tags fixed; create a branch from a tag when modifying an older prototype.
- Each milestone preserves its code and corresponding README. Use Git history to retain older prototypes instead of copying the entire codebase into version directories.
- Commit, push, merge, and create tags within the user's authorized scope; do not ask again for steps already authorized. A file-edit request does not automatically authorize a remote push.
- Keep API keys in the environment or `.env`. Never include key values in code, logs, documentation, responses, or tool output.
- Before committing or pushing, inspect the diff and staged file list. Keep `.env`, `.tools/`, `runs/`, and other local artifacts in `.gitignore`. Commit trial evidence only when requested and after checking its contents.
