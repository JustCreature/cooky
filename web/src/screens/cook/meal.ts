import { dayKey } from "../../ui/time";
import type { Meal } from "../macros/AddFoodSheet";

/**
 * The diary day and the likely meal of a dish that is ready now. Until 05:00 a dish belongs to the day on which cooking
 * started: a dinner that is ready at 00:05 is not the breakfast of the next day.
 */
export function mealOf(startedAt: Date, now: Date): { date: string; meal: Meal } {
  const [started, today] = [dayKey(startedAt), dayKey(now)];
  const hour = now.getHours();
  if (hour < 5) return { date: started, meal: started < today ? "dinner" : "snack" };
  if (hour < 11) return { date: today, meal: "breakfast" };
  return { date: today, meal: hour < 16 ? "lunch" : "dinner" };
}
