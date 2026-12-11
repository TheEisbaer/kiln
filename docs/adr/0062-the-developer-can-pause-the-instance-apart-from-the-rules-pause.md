---
status: accepted
---

# The developer can pause the instance, apart from the rule's pause

The instance is paused by a rule when a failure is not about one card, and the pause ends by itself once its cause is gone (ADR 0016, rule 3). The developer had no pause of their own. Before a restart of the machine, an update of the container engine or work that needs its memory, the only way to keep runs from starting was to stop the core, which also stops the board, the credential's renewal and the publishing. ADR 0055 says that any further fact about the instance is added to its record by a decision. This is that decision. The developer decided it on 2026-12-11.

1. **The developer's pause is a fact of the instance of its own**, beside the rule's pause. The instance's record holds when the developer paused it, and each pause and resume is one step with its entry (ADR 0055, ADR 0042).
2. **The two pauses are independent.** Only the developer's resume ends the developer's pause. The rule's pause starts and ends by its own rule and never starts or ends the developer's, and a resume never ends the rule's.
3. **Under either pause no run starts, and everything else goes on.** Runs in flight go on to their end, and publishing, the check results, the replies, the credential's renewal and the automatic update go on as under the rule's pause.
4. **The developer's pause outlasts a restart of the core and an update**, since the store keeps it.
5. **Pause and resume are the developer's moves on the instance.** They are counted on no card, and as no intervention, like turning automatic merging on again (ADR 0019).

Others do the same: Jenkins's "quiet down", made before a restart, starts no new build, lets the builds in progress finish, and is ended by a move of its own.

## What this changes in earlier decisions

- **ADR 0055:** "Two facts belong to no card: that the instance is paused (ADR 0016), and that automatic merging is off after a failed update (ADR 0019)." There are now three: the developer's pause is the third. It is added in the way the consequences of ADR 0055 ask, so ADR 0055's rules still hold.
- **ADR 0016, rule 3**, does not change. The developer's pause is no failure, and the rule's pause works as before.

## Considered options

- **One pause, with its cause**: one fact instead of two, but the end of the rule's cause would end a pause the developer made, or the rule would have to know who paused the instance and leave the developer's pause alone, which amounts to two facts again.
- **Stopping the core**: nothing new is built, but the board, the credential's renewal and the publishing stop with it, and the developer cannot see when the runs in flight are over.

## Consequences

- A pause the developer forgets holds until they resume it. The page says since when it holds.
- The page has a control for the instance itself, the pause button in the toolbar, beside its controls for cards.
