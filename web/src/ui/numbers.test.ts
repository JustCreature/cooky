import { expect, test } from "vitest";

import { parseAmount } from "./numbers";

test.each([
  ["12", 12],
  ["3,5", 3.5],
  [" 0.4 ", 0.4],
  ["", undefined],
  ["abc", undefined],
  ["-5", undefined],
  ["1,2,3", undefined],
])("reads %j as %s", (text, value) => {
  expect(parseAmount(text)).toBe(value);
});
