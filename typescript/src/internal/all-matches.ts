import type {Locator} from "../index.js";

// AllMatchesSlot is what allMatches() builds: a boundingBoxes() slot that expands into every match.  It
// lives here rather than in index.ts so the client can recognise it without it joining the public API.
export class AllMatchesSlot {
  constructor(readonly locator: Locator | string, readonly options: AllMatchesOptions = {}) {}
}

/** Options for an allMatches() slot. */
export interface AllMatchesOptions {
  /** The slot may match nothing, contributing no boxes, instead of failing as a missing element. */
  allowNone?: boolean | undefined;
  /** Drop matches whose box has zero width or zero height, instead of waiting for them to lay out. */
  skipZeroSize?: boolean | undefined;
}
