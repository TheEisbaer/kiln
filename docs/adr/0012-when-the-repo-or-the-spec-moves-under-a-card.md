---
status: superseded in part by ADR 0063
---

# A moving repo sends a card back to implement; a spec that cannot be built sends it back to spec

> Revised in part by ADR 0063: a card that cannot merge because of a conflict with main returns to implement as a collision, counted apart from the send-backs; for a failed required check it returns as a send-back, as before.

The target repo keeps changing while a card is in progress. Kiln reacts only when something is actually wrong, and uses the stages it already has instead of separate machinery. Keeping every branch current all the time is machinery of its own, and it still ends in conflicts that need the developer.

1. **Merely behind: nothing while the pull request waits at the Git host.** A card back in implement for another reason first has main merged into its branch (docs/settled.md, ADR 0012).
2. **Cannot merge: back to implement.** When the Git host reports a conflict or a failed required check, the card returns to implement exactly as if review had sent it back, and review runs again. No intervention.
3. **The spec cannot be built as written: back to spec.** Implement or review can return a card to spec, whatever the cause (the repo moved, or the spec was wrong). The agent raises it with a reason; the developer decides at approval. This is an unplanned intervention and is counted.
4. **No coordination between cards in progress.** Kiln does not predict or prevent overlaps between branches.

The line between 2 and 3: would the result differ from what was approved? If only the code has to be adjusted, it is a conflict; if what gets built would change, it is a spec problem.

## Consequences

- A revised spec is written knowing what is already on the card's branch, and says what is kept and what is redone.
- An agent that returns cards to spec too readily shows up in the intervention count; one that quietly builds something else is what review against the spec has to catch.
