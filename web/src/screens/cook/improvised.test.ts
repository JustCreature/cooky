import { expect, test } from "vitest";

import { type Improvised, shareOf } from "./improvised";

const share = (person: "person1" | "person2", percent: number): Improvised["eaten"][number] => ({ person, percent, date: "2026-12-30", meal: "lunch" });

test("what somebody has eaten of a dish counts all of their meals", () => {
  const eaten = [share("person1", 50), share("person1", 10.4), share("person2", 30)];
  expect(shareOf("person1", eaten)).toBe(60);
  expect(shareOf("person2", eaten)).toBe(30);
  expect(shareOf("person2", [share("person1", 100)])).toBe(0);
  expect(shareOf("person1", [share("person1", 70), share("person1", 40)])).toBe(100);
});
