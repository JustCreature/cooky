import { Pressable, StyleSheet, Text, View } from "react-native";

import { color, radius } from "../../theme";
import { Button, Card } from "../../ui/controls";
import { addMonths, type DayTotal, formatDate, monthWeeks, type Profile, type Status, status } from "./stats";

// A different shape for each state, so that the calendar also works without telling red from green.
const marks: Record<Status, { sign: string; tint: string; text: string }> = {
  none: { sign: "", tint: color.muted, text: "nothing logged" },
  under: { sign: "▼", tint: color.accent, text: "under the goal" },
  good: { sign: "●", tint: color.green, text: "on target" },
  over: { sign: "▲", tint: color.red, text: "over the goal" },
};

interface MonthCardProps {
  month: string;
  date: string;
  today: string;
  people: Profile[];
  totals: DayTotal[];
  onMonth: (month: string) => void;
  onDate: (date: string) => void;
}

/** Calories of every day against the goal. With two people a day shows one mark for each. */
export function MonthCard({ month, date, today, people, totals, onMonth, onDate }: MonthCardProps) {
  const byDay = new Map(totals.map((total) => [`${total.date} ${total.person}`, total.kcal]));
  return (
    <Card>
      <View style={styles.header}>
        <Button label="‹" name="Previous month" onPress={() => onMonth(addMonths(month, -1))} />
        <Text role="heading" style={styles.title}>{formatDate(month, { month: "long", year: "numeric" })}</Text>
        <Button label="›" name="Next month" onPress={() => onMonth(addMonths(month, 1))} />
      </View>
      <View style={styles.week}>
        {["M", "T", "W", "T", "F", "S", "S"].map((name, index) => (
          <Text key={index} style={styles.weekday}>{name}</Text>
        ))}
      </View>
      {monthWeeks(month).map((week, index) => (
        <View key={index} style={styles.week}>
          {week.map((day, column) => {
            if (!day) return <View key={column} style={styles.day} />;
            const states = people.map((person) => {
              const kcal = byDay.get(`${day} ${person.person}`);
              return { person: person.person, kcal, mark: marks[status(kcal, person.goals.kcal)] };
            });
            const selected = day === date;
            return (
              <Pressable
                key={column}
                role="button"
                aria-label={`${formatDate(day, { month: "long", day: "numeric" })}, ${states.map(({ kcal, mark }) => (kcal ? `${Math.round(kcal)} kcal, ${mark.text}` : mark.text)).join("; ")}`}
                aria-pressed={selected}
                onPress={() => onDate(day)}
                style={[styles.day, styles.filled, selected && styles.selected]}
              >
                <Text style={[styles.number, day === today && styles.today]}>{Number(day.slice(8))}</Text>
                <Text style={styles.marks}>
                  {states.map(({ person, mark }) => (
                    <Text key={person} style={{ color: mark.tint }}>{mark.sign}</Text>
                  ))}
                </Text>
                {people.length === 1 && <Text style={styles.kcal}>{states[0]?.kcal ? Math.round(states[0].kcal) : ""}</Text>}
              </Pressable>
            );
          })}
        </View>
      ))}
      <View style={styles.legend}>
        {(["good", "under", "over"] as const).map((key) => (
          <Text key={key} style={styles.legendText}>
            <Text style={{ color: marks[key].tint }}>{marks[key].sign}</Text> {marks[key].text}
          </Text>
        ))}
      </View>
    </Card>
  );
}

const styles = StyleSheet.create({
  header: { flexDirection: "row", alignItems: "center", gap: 8 },
  title: { flex: 1, color: color.text, fontSize: 17, fontWeight: "700", textAlign: "center" },
  week: { flexDirection: "row", gap: 4 },
  weekday: { flex: 1, color: color.muted, fontSize: 12, textAlign: "center" },
  day: { flex: 1, minHeight: 46, alignItems: "center", justifyContent: "center", borderWidth: 1, borderColor: "transparent" },
  filled: { backgroundColor: color.control, borderRadius: radius.control },
  selected: { borderColor: color.accent, backgroundColor: color.accentSoft },
  number: { color: color.text, fontSize: 14, fontWeight: "600" },
  today: { color: color.accent, fontWeight: "800" },
  marks: { minHeight: 12, fontSize: 9, lineHeight: 12, letterSpacing: 2 },
  kcal: { color: color.muted, fontSize: 10, lineHeight: 12 },
  legend: { flexDirection: "row", flexWrap: "wrap", justifyContent: "center", gap: 14, paddingTop: 4 },
  legendText: { color: color.muted, fontSize: 12 },
});
