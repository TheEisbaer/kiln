---
status: accepted
---

# A collision with main counts apart from the send-backs, with a bound of its own

A card whose change no longer merges onto main returns to implement as if review had sent it back (ADR 0012, rule 2), and that counts as a send-back, so that the loop stays bounded whoever sends the card back (ADR 0054, rule 3). With several cards in flight, most collisions came from another card's merge, often from two cards adding lines to the same file, and not from a fault in the card's own change. They still used up its two send-backs, so a card whose change had passed review could end under "needs you", and the next round ran on the stronger model (ADR 0030) for no reason of its own. The developer decided on 2026-12-11 to count collisions apart.

1. **A collision is a return to implement by the rule because main moved** and the change no longer merges onto it. A branch that still holds Kiln's conflict markers when it is published is the same collision, found again.
2. **A collision adds one to the card's number of collisions**, not to its send-backs. The number is one more small fact beside the send-backs, kept the same way (ADR 0054).
3. **The bound is three.** A collision when the number is three already sends the card to implement, needing the developer, instead of a fourth round, and it is counted too.
4. **A failed required check on the Git host stays a send-back** (ADR 0054, rule 3).
5. **A collision does not move implement to the stronger model.** ADR 0030 moves it after a send-back, and a collision is none.
6. **The developer's moves leave the number, and approving a spec sets it to 0** with the send-backs.

Others do not hold such a failure against the change either: in Zuul's dependent pipeline, a change behind one that failed is tested again without it, since it is not clear which of the two the failure belongs to.

## What this changes in earlier decisions

- **ADR 0054, rule 3:** "A conflict or a failed check on the Git host counts as a send-back." Only a failed check counts as a send-back now. A conflict with main is a collision, bounded by rule 3 above instead of by the two send-backs. ADR 0054 also says the card carries "two more small facts"; the number of collisions is a third, added by this decision as its consequences ask. The rest of ADR 0054 holds.
- **ADR 0012, rule 2:** "the card returns to implement exactly as if review had sent it back". For a conflict it returns as a collision, and for a failed required check as a send-back. Either way review runs again and it is no intervention, and the line between rules 2 and 3 holds.

## Considered options

- **A collision stays a send-back, as in ADR 0054**: one bound for every way back, but a card pays for other cards' merges with its own rounds and with the stronger model.
- **A collision with no bound**: no card waits for the developer because of other cards, but a card that collides again and again would loop without end, which ADR 0015 bounds the loop against.
- **Fewer collisions instead, by merging the lines of `docs/settled.md` as a union**: it removes the most frequent collision without a new count. It helps that file only, and stays an option if collisions stay frequent.

## Consequences

- A card can go through three collision rounds and two send-back rounds before it needs the developer, and each round costs an implement run and a review. A resumed implement session gets longer by them, since ADR 0053, rule 4, bounds failed attempts only.
- Collisions are a measure of their own. Many of them point at a file that many cards change.
