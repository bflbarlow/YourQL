# Qwen3.6 — "New Dashboard" Build Diagnosis

> **Status:** Diagnosis only. No code changes are proposed here; this document
> captures *why* the model behaved the way it did during one failed dashboard
> build, so the behaviour can be reasoned about and (if warranted) mitigated.
> Sibling documents: `GLM_REASONING_TOKEN_FINDINGS.md` (reasoning-budget
> starvation), `RISK_ANALYSIS_LOG.md` (the 2026-12-12 streaming-timeout fix),
> `AGENT_READ_FIRST.md` §3.10 (streaming timeouts).
>
> **Incident date:** 2026-12-12 · **Surface:** Viz Page (Dashboard) builder ·
> **Model:** Qwen3.6 (reasoning model, via the user's configured provider).

---

## 1. Summary

A fresh "New Dashboard" build ran **16 rounds**, produced **15 tool calls**, and
**never finished** — it stalled on the round that had to write the YAML manifest
and was then killed by the streaming client's absolute 300 s timeout.

The headline is *not* that the model made a single hard mistake. It is that the
model **lost the thread of a long, multi-artifact plan**: it produced the three
artifacts out of order, reverted to one it had already finished, threw away and
rewrote the largest artifact, narrated instead of acting, and finally
over-thought the one step that needed the most integration.

The timeout that ended the run was a **separate, already-fixed defect in our
transport** (an absolute `http.Client.Timeout` applied to an SSE stream; see
`RISK_ANALYSIS_LOG.md`, 2026-12-12). It is *not* the cause of the confusion — the
model had already failed to produce the required tool call before the connection
was cut. This document is about the confusion.

---

## 2. The evidence (builder round log)

The builder emits a `phase` event per round, a `waiting` heartbeat while the
model is streaming, and a `tool`/`artifact` event per tool call. The observed
sequence:

| Round | Waited | Model text (visible) | Tool call | Artifact |
|---|---|---|---|---|
| 1 | 6 s | "…Let me start by exploring the data to confirm column names and sample values." (4.4 KB) | `query_database` | — |
| 2 | — | — | `query_database` | — |
| 3 | — | — | `query_database` | — |
| 4 | — | — | `write_query` | sql |
| 5 | — | — | `write_query` | sql |
| 6 | — | — | `write_query` | sql |
| 7 | — | — | `write_query` | sql |
| 8 | — | — | `write_query` | sql |
| 9 | — | — | `write_query` | sql |
| 10 | — | — | `write_query` | sql |
| 11 | — | — | `write_query` | sql |
| 12 | — | — | `write_query` | sql |
| 13 | 27 s | "…Now let me write the HTML. I'll write it in chunks since it will be large." (723 B) | `write_html` | html |
| **14** | — | — | **`write_query`** | **sql** |
| 15 | 21 s | "…let me **rewrite** the HTML properly **without CDN links** and with proper data handling:" (464 B) | `write_html` | html |
| 16 | **300 s** | "Now let me write the YAML manifest with all queries, parameters, and libraries:" (402 B) | **none** | — |

Observed totals: **3× `query_database`, 10× `write_query`, 2× `write_html`**,
then a silent round → `SSE stream error: context deadline exceeded`.

The intended order, per the builder prompt, is:
`introspect_schema → query_database → write_query (one per query) → write_html →
write_yaml → preview_vizpage → save_vizpage → finish_vizpage`.

---

## 3. What went wrong — four compounding failure modes

### 3.1 Plan drift (the core problem)

Read the artifact column top to bottom:

```
sql sql sql  …  sql   html   sql   html   (yaml: never)
                   ↑           ↑
              started HTML   went BACK to SQL
```

The model followed the intended order, then **reverted**: after starting the
HTML (round 13) it went *back* to writing SQL (round 14), then rewrote the HTML
(round 15). This oscillation is the signature of a model that is **not holding a
stable plan**. Each round it appears to do whatever is locally most plausible
against the transcript, instead of answering the only question that matters —
*"which artifact is still missing?"* — and acting on it.

Contributing factors:

- **Growing context.** By round 14 the model's own (large) HTML document is in
  the message history. Earlier decisions are far away; the recent artifact is
  close. Attention and recency effects degrade a long-range plan.
- **No visible checklist.** Nothing re-asserts "SQL ✓ · HTML ✓ · YAML ✗" each
  round. The model must *re-derive* progress by re-reading a huge transcript
  every turn — and it re-derived it wrongly.
- **Many rounds.** ~15 model turns of one build; each is a fresh sampling with
  the plan decaying a little further.

### 3.2 Prior override (training habits fighting the constraints)

Two clean instances:

- **CDN links (round 13 → 15).** The first HTML used `<script src>` / `<link
  href>`. The builder prompt forbids this in explicit terms ("NEVER write
  `<script src=...>` or `<link href=...>`; there is no network; libraries are
  declared in the manifest and inlined by the engine"). The model followed the
  **dominant prior** from its training data — most HTML examples load libraries
  from a CDN — instead of the explicit instruction. Because the violation was
  not caught until the model itself noticed, it then **discarded the whole page
  and rewrote it**, the most expensive possible recovery.
- **Chatty narration (rounds 1 and 16).** "Let me start by…" and "Now let me
  write…" are *assistant-chat* behaviour applied to a *tool-calling* task. The
  model describes the next action in prose instead of emitting the tool call.
  Two entire turns (1 and 16) were spent this way, and round 16's narration is
  where the run died.

Both are the classic pattern: under a heavy task a model **reverts to its
strongest prior**, and "load JS from a CDN" and "narrate your plan" are very
strong priors. The builder's rules run against the grain, so they need to be
*enforced*, not merely *stated*.

### 3.3 Reasoning overshoot at synthesis (round 16)

Round 16 is the highest-integration step: consolidate **all queries, all
parameters, and all libraries** into the YAML manifest. The model announced the
intent, produced ~402 B, and then went silent for the full 300 s window. For a
reasoning model this is the classic end-of-task blow-up — the deliberation
balloons while reconciling ten queries, their parameters, and the library ids,
the visible output is just a preamble, and the actual tool call never lands.
(Inference: we have the stream log, not the model's raw reasoning trace, so the
mechanism — over-long hidden reasoning vs. a truncated/stalled stream — cannot
be told apart from the builder log alone. Either way, no tool call was
produced.)

### 3.4 Over-fragmentation

**Ten `write_query` calls.** The prompt explicitly says "prefer ONE query that
serves all charts; shape the data in JavaScript," and that `write_query` is
called "once per named query." Ten rounds means the model decomposed by
entity/chart instead of compressing. Combined with three exploration rounds,
that is **13 rounds spent before any HTML existed** — most of the budget burned
on work the prompt asked it to collapse.

---

## 4. The unifying explanation

Qwen3.6 did not "break". It exhibited **compounding state loss**:

1. No committed plan **+** an ever-growing context **→** drift
   (sql → html → sql → html).
2. Strong training priors **→** hard-constraint violation (CDN) and chat-instead-
   of-act behaviour.
3. Each mistake forced an **expensive full rewrite** rather than a small edit,
   which enlarged the context further and made the next drift more likely.
4. At the step needing the most integration (YAML), the **reasoning spend
   spiked** and the output collapsed to a preamble with no tool call.

Reasoning models are especially prone to this shape of failure: long deliberation
that does not converge to terse, decisive tool calls on large multi-step
synthesis tasks, with a "helpful prose" prior leaking into a protocol that wants
silent, structured actions.

### In one sentence

> The build was long and integration-heavy, the model's context kept growing,
> its instructions fought its strongest priors, and nothing re-anchored its plan
> each turn — so it oscillated between artifacts, rewrote work, narrated instead
> of acting, and finally over-thought the one step that mattered.

---

## 5. Signals worth watching for (reusable checklist)

These are the cheap diagnostics that predicted this failure, in order of
severity:

1. **Artifact order out of sequence** — e.g. `write_query` *after* `write_html`.
   Almost always means the plan has been lost.
2. **A full-artifact rewrite** (`write_html` → `write_html`) rather than an
   `edit_artifact` fix. Wasted work that also bloats context.
3. **A hard-constraint violation that the prompt forbade** (`<script src>`,
   `<link href>`, `data_source_id`, a `filters:` block). Prior is winning.
4. **Narration without a tool call** in a round ("Let me…", "Now let me…"). In a
   tool-calling build this is a wasted turn at best, a stall at worst.
5. **More than a couple of `write_query` calls.** The prompt wants one query;
   many means over-decomposition.
6. **A long `waiting` pause on an integration round** (assemble manifest, first
   full HTML). The reasoning-spend risk is highest exactly here.

---

## 6. Recommendations (diagnostic; not implemented here)

Ordered roughly by leverage. None of these is a code change in this document.

- **Re-anchor the plan every round.** Put a compact, model-visible state line in
  front of each round: *"SQL ✓ · HTML ✓ · YAML ✗ — next: write_yaml."* This
  directly attacks drift; don't make the model infer progress from a giant
  transcript.
- **Enforce constraints at validation time, not after the fact.** A CDN-laden
  HTML should be rejected *before* it costs a full rewrite. The validator already
  knows the "no network / no external URL" rule — surface it as a hard error the
  moment the artifact is written.
- **Suppress narration.** Tell the model (and/or strip) prose that precedes a
  tool call; make "act, don't announce" explicit and observable.
- **Pin the query plan.** Require the query set to be declared up front so ten
  `write_query` rounds cannot happen.
- **Cap reasoning effort for authoring.** Our starvation/stall guard now disables
  reasoning after a bad round, but that is a safety net. The deeper fix is to
  not hand a reasoning model one large synthesis step — or to bound its thinking
  explicitly.
- **A/B a non-reasoning / more tool-disciplined model** for this authoring task
  (the GLM finding doc already flagged this for a different model).

---

## 7. Relationship to the streaming-timeout fix

Two defects overlapped in this run and should not be conflated:

| Defect | Nature | Status |
|---|---|---|
| Model confusion (this document) | Behaviour: plan drift, prior override, reasoning overshoot, over-fragmentation | Diagnosed; mitigations proposed above |
| `SSE stream error: context deadline exceeded` | Our transport: `http.Client.Timeout` (absolute) applied to an SSE body | **Fixed** — idle watchdog + `ErrStreamStalled` + builder round-retry (`RISK_ANALYSIS_LOG.md` 2026-12-12, `AGENT_READ_FIRST.md` §3.10) |

The transport fix means a *healthy* long stream is no longer cut off, and a
*genuinely stalled* round is now retried (with reasoning disabled on the first
stall) instead of ending the build. It does **not** cure the plan drift that
produced the stall in the first place; that requires the re-anchoring / enforcement
work in §6.

---

## 8. Raw numbers

| Metric | Value |
|---|---|
| Rounds shown | 16 (15 completed + 1 stalled) |
| Tool calls | 15 (`query_database` ×3, `write_query` ×10, `write_html` ×2) |
| Rounds spent before first HTML | 13 |
| Full-artifact rewrites | 1 (`write_html` discarded and redone for CDN links) |
| Narration-only rounds (no tool call) | 2 (rounds 1 and 16) |
| Hard-constraint violations | 1 (CDN `<script src>` / `<link href>` in round 13) |
| Final stall | 300 s, 402 B text, 0 tool args, then context-deadline error |
| Terminal outcome | Build failed; no YAML manifest; no saved dashboard |
