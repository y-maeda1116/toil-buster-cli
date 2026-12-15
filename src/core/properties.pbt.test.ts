// プロパティベーステスト（fast-check）。
// 性質は、別途の検証（形式証明）で確かめたものと同じ。モデルをテスト内に素朴に書いて実装と比べる。
// 境界の値（一致しない文字で 0 件、窓の端ちょうど、バケット幅ちょうど、重複なしの重なり）は生成器に混ぜる。
import fc from "fast-check";
import { describe, expect, it, vi } from "vitest";
import { compareGroups, type CompareStatus, type GroupCount } from "./compare.js";
import { parseDuration } from "./duration.js";
import { createSelectState, handleKey, type SelectKey, type SelectState } from "./select.js";
import { computeTimeline, MAX_BUCKETS } from "./timeline.js";
import { InsightsProvider } from "../providers/insights.js";

const RUNS = { numRuns: 500 };

describe("select: 選択位置の不変条件", () => {
  // 候補は小さな文字集合から作る（絞り込みが 0 件にも全件にもなりやすい）
  const choiceArb = fc
    .array(fc.constantFrom("a", "b", "c", "/"), { maxLength: 4 })
    .map((cs) => cs.join(""));
  const choicesArb = fc.array(choiceArb, { minLength: 0, maxLength: 6 });
  // 'z' はどの候補にも一致しない文字（反例: 0 件にして Backspace で戻す）
  const keyArb: fc.Arbitrary<SelectKey> = fc.oneof(
    { weight: 3, arbitrary: fc.constantFrom("a", "b", "c", "/", "A") },
    { weight: 3, arbitrary: fc.constant("z") },
    { weight: 4, arbitrary: fc.constant("backspace") },
    { weight: 3, arbitrary: fc.constantFrom("up", "down") },
    { weight: 1, arbitrary: fc.constantFrom("enter", "escape", "tab", "ab") }
  );

  const inRange = (s: SelectState): boolean =>
    s.filtered.length === 0 || (s.selectedIndex >= 0 && s.selectedIndex < s.filtered.length);

  it("どのキー列の後も、候補があれば位置は 0 以上で候補数未満（Enter でどれかを確定できる）", () => {
    fc.assert(
      fc.property(choicesArb, fc.array(keyArb, { maxLength: 30 }), (choices, keys) => {
        let state = createSelectState(choices);
        expect(inRange(state)).toBe(true);
        for (const key of keys) {
          const result = handleKey(state, key);
          state = result.state;
          expect(inRange(state)).toBe(true);
          expect(state.selectedIndex).toBeGreaterThanOrEqual(0);
          if (key === "enter" && state.filtered.length > 0) {
            expect(result.action).toBe("accept");
            expect(result.value).toBe(state.filtered[state.selectedIndex]);
          }
        }
      }),
      RUNS
    );
  });

  it("一致しない文字で 0 件にして Backspace で戻しても、先頭を選択して Enter で確定できる", () => {
    fc.assert(
      fc.property(
        fc.array(choiceArb, { minLength: 1, maxLength: 6 }),
        fc.integer({ min: 0, max: 5 }),
        fc.integer({ min: 1, max: 3 }),
        (choices, downs, zs) => {
          let state = createSelectState(choices);
          for (let i = 0; i < downs; i++) state = handleKey(state, "down").state;
          for (let i = 0; i < zs; i++) state = handleKey(state, "z").state;
          expect(state.filtered).toEqual([]);
          for (let i = 0; i < zs; i++) state = handleKey(state, "backspace").state;
          expect(state.filtered).toEqual(choices);
          const result = handleKey(state, "enter");
          expect(result.action).toBe("accept");
          expect(state.selectedIndex).toBeGreaterThanOrEqual(0);
        }
      ),
      RUNS
    );
  });

  it("候補があるときの up / down は「範囲内に収めて 1 つ動く」モデルと一致する", () => {
    fc.assert(
      fc.property(
        fc.array(choiceArb, { minLength: 1, maxLength: 6 }),
        fc.array(fc.constantFrom<SelectKey>("up", "down"), { maxLength: 20 }),
        (choices, keys) => {
          let state = createSelectState(choices);
          let model = 0;
          for (const key of keys) {
            state = handleKey(state, key).state;
            model =
              key === "down" ? Math.min(model + 1, choices.length - 1) : Math.max(model - 1, 0);
            expect(state.selectedIndex).toBe(model);
          }
        }
      ),
      RUNS
    );
  });
});

describe("timeline: バケットへの集計", () => {
  const T0 = Date.parse("2026-10-03T09:00:00Z");
  const caseArb = fc
    .record({
      bucketMs: fc.oneof(
        fc.constantFrom(1, 1000, 60_000, 300_000),
        fc.integer({ min: 1, max: 100_000 })
      ),
      buckets: fc.integer({ min: 1, max: 30 }),
      // 窓が幅で割り切れないとき（最後のバケットが短い）も混ぜる
      tail: fc.oneof(fc.constant(0), fc.integer({ min: 0, max: 99_999 })),
    })
    .chain(({ bucketMs, buckets, tail }) => {
      const windowMs = Math.max(1, (buckets - 1) * bucketMs + (tail % bucketMs || bucketMs));
      // 境界: 窓の直前・開始ちょうど・終了の 1 ms 前・終了ちょうど・バケットの継ぎ目
      const edge = fc
        .tuple(fc.integer({ min: 0, max: buckets }), fc.integer({ min: -1, max: 1 }))
        .map(([k, d]) => Math.min(k * bucketMs, windowMs) + d);
      const offsets = fc.oneof(
        fc.integer({ min: -2 * bucketMs, max: windowMs + 2 * bucketMs }),
        edge,
        fc.constantFrom(-1, 0, windowMs - 1, windowMs)
      );
      return fc.record({
        bucketMs: fc.constant(bucketMs),
        windowMs: fc.constant(windowMs),
        offsets: fc.array(offsets, { maxLength: 60 }),
      });
    });

  it("窓内のイベントはちょうど 1 つのバケット（[start, end) に入るもの）に数えられ、窓外は数えない", () => {
    fc.assert(
      fc.property(caseArb, ({ bucketMs, windowMs, offsets }) => {
        const window = { start: new Date(T0), end: new Date(T0 + windowMs) };
        const events = offsets.map((o) => ({ timestamp: new Date(T0 + o), message: "" }));
        const buckets = computeTimeline(events as never, window, bucketMs);

        // バケット数は ceil(窓 / 幅)、区間は隙間なく重ならず、最後は窓の終わりで切れる
        expect(buckets).toHaveLength(Math.ceil(windowMs / bucketMs));
        expect(buckets[0]!.start.getTime()).toBe(window.start.getTime());
        expect(buckets.at(-1)!.end.getTime()).toBe(window.end.getTime());
        for (let i = 1; i < buckets.length; i++) {
          expect(buckets[i]!.start.getTime()).toBe(buckets[i - 1]!.end.getTime());
        }

        // モデル: 各イベントについて、含むバケットを数え上げる（ちょうど 1 つ、窓外は 0）
        for (const [i, b] of buckets.entries()) {
          const expected = offsets.filter(
            (o) => T0 + o >= b.start.getTime() && T0 + o < b.end.getTime()
          ).length;
          expect(b.count, `bucket ${i}`).toBe(expected);
        }
        const inWindow = offsets.filter((o) => o >= 0 && o < windowMs).length;
        expect(buckets.reduce((s, b) => s + b.count, 0)).toBe(inWindow);
      }),
      RUNS
    );
  });

  it("バケット数が上限を超えるときだけ例外にする", () => {
    fc.assert(
      fc.property(
        fc.integer({ min: 1, max: 1000 }),
        fc.integer({ min: 1, max: 5000 }),
        (windowMs, bucketMs) => {
          const window = { start: new Date(T0), end: new Date(T0 + windowMs) };
          const n = Math.ceil(windowMs / bucketMs);
          if (n > MAX_BUCKETS) {
            expect(() => computeTimeline([], window, bucketMs)).toThrow();
          } else {
            expect(computeTimeline([], window, bucketMs)).toHaveLength(n);
          }
        }
      ),
      RUNS
    );
  });
});

describe("duration: parseDuration", () => {
  const UNIT = { s: 1000, m: 60_000, h: 3_600_000, d: 86_400_000 } as const;
  const unitArb = fc.constantFrom("s", "m", "h", "d");

  it("正の整数 + 単位なら、0 より大きい「値 × 単位のミリ秒」になる", () => {
    fc.assert(
      fc.property(
        fc.oneof(fc.constantFrom(1, 2, 59, 60, 1000), fc.integer({ min: 1, max: 100_000 })),
        unitArb,
        // 先頭の 0 埋め（"007m"）も同じ値
        fc.integer({ min: 0, max: 3 }),
        (v, u, pad) => {
          const ms = parseDuration(`${"0".repeat(pad)}${v}${u}`);
          expect(ms).toBe(v * UNIT[u]);
          expect(ms).toBeGreaterThan(0);
        }
      ),
      RUNS
    );
  });

  it("0 以下・単位なし・未知の単位・符号や小数は拒否する", () => {
    fc.assert(
      fc.property(
        fc.oneof(
          unitArb.chain((u) => fc.integer({ min: 1, max: 4 }).map((n) => `${"0".repeat(n)}${u}`)),
          fc.constantFrom("", "m", "10", "-5m", "1.5h", "+1h", "10w", "10 m", "1h ", "１０m"),
          fc.integer({ min: 1, max: 999 }).map((n) => `${n}`),
          fc
            .tuple(fc.integer({ min: 1, max: 999 }), fc.constantFrom("w", "M", "H", "ms", "y"))
            .map(([n, u]) => `${n}${u}`)
        ),
        (s) => {
          expect(() => parseDuration(s)).toThrow();
        }
      ),
      RUNS
    );
  });
});

describe("compare: 前回との比較", () => {
  // パターンは小さな集合から重複なしで作る（今回・前回で重なりやすい）
  const patternsArb = fc.uniqueArray(fc.constantFrom("a", "b", "c", "d", "e", "f"), {
    maxLength: 6,
  });
  const groupsArb = patternsArb.chain((ps) =>
    fc
      .array(fc.integer({ min: 1, max: 20 }), { minLength: ps.length, maxLength: ps.length })
      .map((cs): GroupCount[] => ps.map((pattern, i) => ({ pattern, count: cs[i]! })))
  );

  const modelStatus = (count: number, prev: number): CompareStatus =>
    prev === 0 ? "new" : prev < count ? "increased" : count < prev ? "decreased" : "unchanged";

  it("今回か前回にあるパターンは、ちょうど 1 回ずつ出る（重複なし・取りこぼしなし）", () => {
    fc.assert(
      fc.property(groupsArb, groupsArb, (cur, prev) => {
        const result = compareGroups(cur, prev);
        const patterns = result.map((r) => r.pattern);
        expect(new Set(patterns).size).toBe(patterns.length);
        const union = new Set([...cur, ...prev].map((g) => g.pattern));
        expect(new Set(patterns)).toEqual(union);
      }),
      RUNS
    );
  });

  it("状態と件数は定義どおり（前回 0 は new、同じなら unchanged は前回 1 以上のときだけ、前回にだけあれば resolved）", () => {
    fc.assert(
      fc.property(groupsArb, groupsArb, (cur, prev) => {
        const curMap = new Map(cur.map((g) => [g.pattern, g.count]));
        const prevMap = new Map(prev.map((g) => [g.pattern, g.count]));
        for (const r of compareGroups(cur, prev)) {
          const c = curMap.get(r.pattern);
          const p = prevMap.get(r.pattern) ?? 0;
          expect(r.prevCount).toBe(p);
          if (c === undefined) {
            expect(r.status).toBe("resolved");
            expect(r.count).toBe(0);
            expect(r.delta).toBe(-p);
          } else {
            expect(r.count).toBe(c);
            expect(r.delta).toBe(c - p);
            expect(r.status).toBe(modelStatus(c, p));
            if (r.status === "unchanged") {
              expect(c).toBe(p);
              expect(p).toBeGreaterThan(0);
            }
          }
        }
      }),
      RUNS
    );
  });
});

describe("insights: StartQuery の時間窓", () => {
  it("startTime / endTime はエポック秒の整数で、窓を取りこぼさない（開始は切り捨て、終了は切り上げ）", async () => {
    // ミリ秒の端数あり・秒ちょうど・境界（エポック直後など）を混ぜる
    const msArb = fc.oneof(
      fc.integer({ min: 0, max: 4_102_444_800_000 }),
      fc.integer({ min: 0, max: 4_102_444_800 }).map((s) => s * 1000),
      fc.integer({ min: 0, max: 4_102_444_800 }).map((s) => s * 1000 + 999),
      fc.integer({ min: 0, max: 4_102_444_800 }).map((s) => s * 1000 + 1)
    );
    await fc.assert(
      fc.asyncProperty(
        msArb,
        fc.integer({ min: 0, max: 7 * 86_400_000 }),
        async (startMs, widthMs) => {
          const send = vi.fn(async () => ({ queryId: "q" }));
          const provider = new InsightsProvider(send as never);
          await provider.startQuery({
            logGroups: ["/a"],
            start: new Date(startMs),
            end: new Date(startMs + widthMs),
            queryString: "stats count()",
            limit: 10,
          });
          const input = (
            send.mock.calls[0] as unknown as [{ input: { startTime: number; endTime: number } }]
          )[0].input;
          expect(Number.isInteger(input.startTime)).toBe(true);
          expect(Number.isInteger(input.endTime)).toBe(true);
          expect(input.startTime * 1000).toBeLessThanOrEqual(startMs);
          expect(startMs - input.startTime * 1000).toBeLessThan(1000);
          expect(input.endTime * 1000).toBeGreaterThanOrEqual(startMs + widthMs);
          expect(input.endTime * 1000 - (startMs + widthMs)).toBeLessThan(1000);
        }
      ),
      RUNS
    );
  });
});
