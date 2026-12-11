export type SelectKey =
  | string // 1 文字の入力 (絞り込みクエリに追加)
  | "enter"
  | "escape"
  | "up"
  | "down"
  | "backspace";

export interface SelectState {
  readonly choices: readonly string[];
  readonly query: string;
  readonly filtered: readonly string[];
  readonly selectedIndex: number;
}

export interface SelectResult {
  readonly state: SelectState;
  /** accept = Enter 確定 / cancel = Esc 中断。それ以外は継続。 */
  readonly action?: "accept" | "cancel";
  readonly value?: string;
}

/**
 * 選択位置を 0 〜 len - 1 に収める（候補が 0 件なら 0）。
 * 0 件のときに -1 にすると、Backspace で候補が戻っても -1 のままで、Enter が効かなくなる。
 */
const clampIndex = (index: number, len: number): number =>
  len === 0 ? 0 : Math.min(Math.max(index, 0), len - 1);

const filterChoices = (choices: readonly string[], query: string): readonly string[] => {
  const q = query.toLowerCase();
  return choices.filter((c) => c.toLowerCase().includes(q));
};

export const createSelectState = (choices: readonly string[]): SelectState => ({
  choices,
  query: "",
  filtered: choices,
  selectedIndex: 0,
});

export function handleKey(state: SelectState, key: SelectKey): SelectResult {
  switch (key) {
    case "enter": {
      const value = state.filtered[state.selectedIndex];
      if (value === undefined) return { state };
      return { state, action: "accept", value };
    }
    case "escape":
      return { state, action: "cancel" };
    case "down":
      return {
        state: {
          ...state,
          selectedIndex: clampIndex(state.selectedIndex + 1, state.filtered.length),
        },
      };
    case "up":
      return {
        state: {
          ...state,
          selectedIndex: clampIndex(state.selectedIndex - 1, state.filtered.length),
        },
      };
    case "backspace": {
      const query = state.query.slice(0, -1);
      const filtered = filterChoices(state.choices, query);
      return {
        state: {
          ...state,
          query,
          filtered,
          selectedIndex: clampIndex(state.selectedIndex, filtered.length),
        },
      };
    }
    default: {
      if (key.length !== 1) return { state }; // 制御キーなどは無視
      const query = state.query + key;
      const filtered = filterChoices(state.choices, query);
      return {
        state: {
          ...state,
          query,
          filtered,
          selectedIndex: clampIndex(state.selectedIndex, filtered.length),
        },
      };
    }
  }
}
