import { expect, test } from "vitest";

import { parseAmount, parseWhole, readAmount } from "./numbers";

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

test.each([
  ["1900", 1900],
  [" 65 ", 65],
  ["0", 0],
  ["2,000", 2000],
  ["2.000", 2000],
  ["2 000", 2000],
  ["2\u202f000", 2000], // the narrow space that some keyboards and websites use
  ["1,234,567", 1234567],
  ["12,5", undefined], // not a whole number
  ["2,00", undefined],
  ["2,0000", undefined],
  ["1.234,567", undefined],
  ["-5", undefined],
  ["2k", undefined],
  ["", undefined],
])("reads %j as the whole number %s", (text, value) => {
  expect(parseWhole(text)).toBe(value);
});
