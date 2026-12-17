import {defineConfig} from "vitest/config";

// The multi-worker end-to-end suite.  Every knob here is load-bearing:
//
//   globalSetup      starts two Chromes, in the main process, and provides their connection to
//                    the workers - so the browsers are genuinely shared rather than one browser per
//                    file pretending to be.  connect() deals the three workers to them by
//                    VITEST_POOL_ID, so two workers share one Chrome and the third has the other.
//   pool: "forks"    each test file gets its own OS process.  This is the point: the topology
//                    claim is about worker *processes*, and a thread pool would not test it.
//   fileParallelism  the files must run at the same time, or the rendezvous barriers below never
//   + maxWorkers     release and the suite fails - which is the correct outcome, because a serial
//                    run has not exercised concurrent workers at all.
//
// The pool knobs are top-level rather than under `poolOptions.forks`: Vitest 4 removed
// `poolOptions` (and `minWorkers`), and the top-level spellings mean the same thing on Vitest
// 3.2.4+, 4 and 5.  Earlier 3.x releases reject a bare `maxWorkers` below their default minimum.
export default defineConfig({
  test: {
    environment: "node",
    globalSetup: ["./test/e2e/global-setup.ts"],
    include: ["test/e2e/worker-*.e2e.test.ts"],
    pool: "forks",
    fileParallelism: true,
    maxWorkers: 3,
    isolate: true,
    testTimeout: 60_000,
    hookTimeout: 60_000,
  },
});
