import type {Locator} from "../index.js";

// AllMatchesSlot is what allMatches() builds: a boundingBoxes() slot that expands into every match.  It
// lives here rather than in index.ts so the client can recognise it without it joining the public API.
export class AllMatchesSlot {
  constructor(readonly locator: Locator | string) {}
}
