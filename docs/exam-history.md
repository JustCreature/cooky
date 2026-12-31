# History of the exams

`make exam` adds a line for each complete exam. A score only says something next to another one of the same model: models answer
differently every time, and new cases make an exam harder. "Not passed" names the cases, and what somebody noted about the run is in the last column.

| When | Version | Model | Score | Passed | Longer talks | Requests | Not passed | Note |
|---|---|---|---|---|---|---|---|---|
| 2026-12-30 22:27 | 197ba18 | gemini-3.5-flash-lite | 87.0 | 47 of 54 | 6 of 7 | 223 | two pieces, and nobody knows what one weighs; a different amount for each; a meal takes its ingredients out of the fridge once; remove a dinner, and log it as the recipe is now; which ingredients are missing; stop all timers; stop the timer with 3 minutes; long: three corrections of a dinner | The old assistant, which called the endpoints. The longer talks ran with 7b9f389 |
| 2026-12-30 23:02 | 197ba18 | gemini-3.1-flash-lite | 81.8 | 45 of 55 | 4 of 7 | 169 | a correction is not a second meal; two pieces, and nobody knows what one weighs; a meal takes its ingredients out of the fridge once; remove a dinner, and log it as the recipe is now; one more package; stop all timers; stop the timer with 3 minutes; long: an evening with a new recipe; long: three corrections of a dinner; long: somebody changes their mind | The old assistant, which called the endpoints. The longer talks ran with 7b9f389 |
| 2026-12-31 09:04 | ed1dddb | gemini-3.1-flash-lite | 90.9 | 50 of 55 | 5 of 7 | 169 | remove a dinner, and log it as the recipe is now; another portion for one of them; remove one entry; long: three corrections of a dinner; long: somebody changes their mind | The new assistant, which chooses actions. Fixes for most of these cases followed |
| 2026-12-31 09:04 | ed1dddb | gemini-3.5-flash-lite | 100.0 | 55 of 55 | 7 of 7 | 158 |  | The new assistant, which chooses actions |
