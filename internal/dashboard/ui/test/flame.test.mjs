import { test } from "node:test";
import assert from "node:assert/strict";
import { build } from "esbuild";

// Run the actual TypeScript helpers without a DOM or a new test dependency.
const bundle = await build({
  entryPoints: ["src/lib/flame.ts"],
  bundle: true,
  format: "esm",
  write: false,
});
const { cpuTree, flatten, layout, timelineTree, hotspots, fork, pathTo } =
  await import(
    "data:text/javascript;base64," +
      Buffer.from(bundle.outputFiles[0].contents).toString("base64")
  );

test("CPU weights stay inclusive and retain call sites", () => {
  const root = cpuTree({
    name: "root",
    value: 100,
    children: [
      {
        name: "a",
        value: 45,
        file: "a.go",
        line: 4,
        samples: 3,
        children: [{ name: "b", value: 25 }],
      },
      { name: "a", value: 15, file: "a.go", line: 8, samples: 1 },
      { name: "c", value: 40, children: [{ name: "b", value: 12 }] },
    ],
  });
  const [a, c] = root.children;
  assert.equal(a.self, 35);
  assert.equal(root.self, 0);
  assert.equal(a.samples, 4);
  assert.deepEqual(a.lines, [4, 8]);
  assert.equal(c.offset, 60);
  assert.deepEqual(
    layout(root, "cpu", false)
      .cells.filter((cell) => cell.row === 1)
      .map((cell) => cell.width),
    [0.6, 0.4],
  );
  const hot = hotspots(root)[0];
  assert.deepEqual([hot.frame.name, hot.self, hot.sites], ["b", 37, 2]);
  assert.equal(
    flatten(root).reduce((sum, f) => sum + f.self, 0),
    100,
  );
});

test("recursion and collapsed wrappers keep real paths", () => {
  const wrapper = "github.com/doganarif/govisual/v3.TraceFunc";
  const f = cpuTree({
    name: "root",
    value: 100,
    children: [
      {
        name: "main.serve",
        value: 100,
        children: [
          {
            name: wrapper,
            value: 100,
            children: [
              {
                name: "rec",
                value: 60,
                children: [{ name: "rec", value: 40 }],
              },
              { name: "leaf", value: 40 },
            ],
          },
        ],
      },
    ],
  });
  assert.equal(fork(f).name, "main.serve");
  assert.equal(hotspots(f)[0].total, 60);
  assert.equal(hotspots(f)[0].self, 60);
  assert.equal(pathTo(f, hotspots(f)[0].frame).length, 5);
  assert.equal(layout(fork(f), "cpu", true).cells.length, 4);
  assert.equal(layout(f, "cpu", false).cells.length, 6);
});

test("timeline self time subtracts overlapping children exactly once", () => {
  const root = timelineTree([
    {
      name: "request",
      duration: 0,
      duration_ns: 105,
      start_ns: 5,
      children: [
        { name: "B", start_ns: 35, duration: 55 },
        { name: "A", start_ns: 15, duration: 55 },
        {
          name: "C",
          start_ns: 90,
          duration: 5,
          next_calls: 0,
          status: "completed",
          type: "middleware",
        },
      ],
    },
  ]);
  assert.equal(root.self, 25);
  const [a, b, c] = root.children;
  assert.equal(c.status, "Stopped here");
  const { cells } = layout(root, "timeline", false);
  assert.notEqual(
    cells.find((x) => x.frame === a).row,
    cells.find((x) => x.frame === b).row,
  );
  assert.equal(cells.find((x) => x.frame === b).x, 30 / 105);
  assert.equal(layout(b, "timeline", false).cells[0].width, 1);
});

test("historical root uses milliseconds, children use nanoseconds", () => {
  const root = timelineTree([
    {
      name: "handler",
      duration: 3,
      children: [{ name: "event", duration: 100 }],
    },
  ]);
  assert.equal(root.self, 2999900);
  assert.equal(timelineTree([]), undefined);
});
