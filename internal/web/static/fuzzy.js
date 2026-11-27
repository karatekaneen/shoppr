// Fuzzy matching of item names, e.g. "mjk" finds "Mjölk" and "hvtmjl" finds
// "Havremjölk". Works in the browser (window.ShopprFuzzy) and in Node for tests.
(function (root) {
  "use strict";

  const SCORE_MATCH = 1;
  const BONUS_WORD_START = 8;
  const BONUS_FIRST_CHAR = 4;
  const BONUS_CONSECUTIVE = 6;
  const PENALTY_GAP = 1;
  const PENALTY_LENGTH = 0.05;

  // foldChar lower-cases a character and strips diacritics, so that "mjolk"
  // matches "Mjölk". It may return an empty string or several characters.
  function foldChar(c) {
    return c.normalize("NFD").replace(/[̀-ͯ]/g, "").toLowerCase();
  }

  // fold folds a string and keeps, for every folded character, the index of
  // the original character it came from.
  function fold(s) {
    let text = "";
    const origin = [];
    let i = 0;
    for (const c of s) {
      for (const f of foldChar(c)) {
        text += f;
        origin.push(i);
      }
      i += c.length;
    }
    return { text, origin };
  }

  function isWordStart(text, j) {
    return j === 0 || !/[\p{L}\p{N}]/u.test(text[j - 1]);
  }

  // match scores how well query matches target. Every query character must
  // appear in target in order. Returns null when there is no match, otherwise
  // the score (higher is better) and the indices of the matched characters in
  // the original target string.
  function match(query, target) {
    target = target.normalize("NFC");
    const q = fold(query).text.replace(/\s+/g, "");
    const t = fold(target);
    const m = q.length;
    const n = t.text.length;
    if (m === 0 || m > n) return null;

    // best[i][j]: best score with q[i] matched at t[j]; from[i][j]: the
    // position q[i - 1] was matched at.
    const best = Array.from({ length: m }, () => new Array(n).fill(-Infinity));
    const from = Array.from({ length: m }, () => new Array(n).fill(-1));

    for (let i = 0; i < m; i++) {
      for (let j = i; j < n; j++) {
        if (t.text[j] !== q[i]) continue;
        let charScore = SCORE_MATCH;
        if (isWordStart(t.text, j)) charScore += BONUS_WORD_START;
        if (j === 0) charScore += BONUS_FIRST_CHAR;

        if (i === 0) {
          best[i][j] = charScore - PENALTY_GAP * Math.min(j, 3) * 0.5;
          continue;
        }
        for (let k = i - 1; k < j; k++) {
          const prev = best[i - 1][k];
          if (prev === -Infinity) continue;
          const gap = j - k - 1;
          const step = gap === 0 ? BONUS_CONSECUTIVE : -PENALTY_GAP * Math.min(gap, 3);
          const score = prev + charScore + step;
          if (score > best[i][j]) {
            best[i][j] = score;
            from[i][j] = k;
          }
        }
      }
    }

    let end = -1;
    for (let j = 0; j < n; j++) {
      if (best[m - 1][j] > (end < 0 ? -Infinity : best[m - 1][end])) end = j;
    }
    if (end < 0 || best[m - 1][end] === -Infinity) return null;

    const positions = [];
    for (let i = m - 1, j = end; i >= 0; i--) {
      positions.push(t.origin[j]);
      j = from[i][j];
    }
    positions.reverse();
    const indices = [...new Set(positions)];
    const score = best[m - 1][end] - PENALTY_LENGTH * target.length;
    return { score, indices };
  }

  // search returns up to limit items matching query, best match first. Items
  // are returned in NFC form so that the indices refer to the returned string.
  // Items are expected to be ordered by relevance (e.g. how often they are
  // bought), which breaks ties.
  function search(query, items, limit) {
    const results = [];
    items.forEach((original, order) => {
      const item = original.normalize("NFC");
      const m = match(query, item);
      if (m) results.push({ item, score: m.score, indices: m.indices, order });
    });
    results.sort((a, b) => b.score - a.score || a.order - b.order);
    return results.slice(0, limit);
  }

  // segments splits item into runs of matched and unmatched characters for
  // highlighting.
  function segments(item, indices) {
    const hits = new Set(indices);
    const out = [];
    let i = 0;
    for (const c of item) {
      const hit = hits.has(i);
      const last = out[out.length - 1];
      if (last && last.hit === hit) {
        last.text += c;
      } else {
        out.push({ text: c, hit });
      }
      i += c.length;
    }
    return out;
  }

  // sameName reports whether two names are equal ignoring case and diacritics.
  function sameName(a, b) {
    return fold(a.trim()).text === fold(b.trim()).text;
  }

  const api = { match, search, segments, sameName };
  root.ShopprFuzzy = api;
  if (typeof module !== "undefined" && module.exports) module.exports = api;
})(typeof globalThis !== "undefined" ? globalThis : this);
