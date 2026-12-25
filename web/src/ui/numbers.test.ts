import { expect, test } from "vitest";

import { parseAmount, readAmount } from "./numbers";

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

test("a form field may be empty, but not malformed", () => {
  expect(readAmount("12,5", "Fat")).toBe(12.5);
  expect(readAmount("0", "Fat")).toBe(0);
  expect(readAmount(" ", "Fat")).toBeUndefined();
  expect(() => readAmount(" 12.5g ", "Fat")).toThrow("Fat: “12.5g” is not a number");
});
