import { useState } from "react";
import { StyleSheet, Text, useWindowDimensions, View } from "react-native";

import { api, unwrap } from "../../api/client";
import { useData } from "../../api/useData";
import { color } from "../../theme";
import { Button, Note } from "../../ui/controls";
import { Pills } from "../../ui/Pills";
import { dayKey, useMinute } from "../../ui/time";
import { AddFoodSheet, type Meal } from "./AddFoodSheet";
import { DiaryCard } from "./DiaryCard";
import { GoalsSheet } from "./GoalsSheet";
import { MonthCard } from "./MonthCard";
import { addDays, addMonths, type Person } from "./stats";
import { SummaryCard } from "./SummaryCard";
import { TrendCard } from "./TrendCard";

export function MacrosScreen() {
  const roomy = useWindowDimensions().width >= 900;
  const today = dayKey(useMinute());
  const [chosen, setChosen] = useState<string>();
  const date = chosen ?? today; // follows midnight until someone picks a day
  const [month, setMonth] = useState(`${today.slice(0, 7)}-01`);
  const [who, setWho] = useState<Person | "both">("me");
  const [adding, setAdding] = useState<Meal>();
  const [editingGoals, setEditingGoals] = useState(false);

  // One request covers the calendar and the 30 days of the trend.
  const [from, to] = [[month, addDays(date, -29)].sort()[0] ?? month, [addDays(addMonths(month, 1), -1), date].sort()[1] ?? date];
  const { data: people, error } = useData("macros", () => unwrap(api.GET("/api/household")));
  const { data: totals } = useData("macros", () => unwrap(api.GET("/api/macros/totals", { params: { query: { from, to } } })), `${from} ${to}`);
  const { data: entries } = useData("macros", () => unwrap(api.GET("/api/macros/diary", { params: { query: { date } } })), date);

  if (!people || !totals || !entries) return <Note>{error ? `Could not load the diary: ${error}` : "Loading…"}</Note>;
  const shown = people.filter(({ person }) => who === "both" || person === who);
  const choose = (day: string) => {
    setChosen(day === today ? undefined : day);
    setMonth(`${day.slice(0, 7)}-01`);
  };
  return (
    <View style={styles.screen}>
      <View style={styles.header}>
        <Text role="heading" style={styles.title}>Macros</Text>
        <Pills
          label="Person"
          options={[...people.map(({ person, display_name }) => ({ value: person, label: display_name })), { value: "both" as const, label: "Both" }]}
          value={who}
          onChange={setWho}
        />
        <Button label="Goals" onPress={() => setEditingGoals(true)} />
      </View>
      <View style={[styles.columns, roomy && styles.row]}>
        <View style={[styles.column, roomy && styles.side]}>
          <MonthCard month={month} date={date} today={today} people={shown} totals={totals} onMonth={setMonth} onDate={choose} />
          {shown.map((person) => (
            <TrendCard key={person.person} person={person} totals={totals} date={date} onDate={choose} />
          ))}
        </View>
        <View style={[styles.column, roomy && styles.fill]}>
          <View style={styles.summaries}>
            {shown.map((person) => (
              <SummaryCard key={person.person} person={person} entries={entries.filter((entry) => entry.person === person.person)} />
            ))}
          </View>
          <DiaryCard date={date} people={shown} entries={entries} onAdd={setAdding} />
        </View>
      </View>
      {adding && <AddFoodSheet date={date} meal={adding} people={people} person={who === "both" ? "me" : who} onClose={() => setAdding(undefined)} />}
      {editingGoals && <GoalsSheet people={people} onClose={() => setEditingGoals(false)} />}
    </View>
  );
}

const styles = StyleSheet.create({
  screen: { gap: 12 },
  header: { flexDirection: "row", flexWrap: "wrap", alignItems: "center", gap: 10 },
  title: { flexGrow: 1, color: color.text, fontSize: 28, fontWeight: "700" },
  columns: { gap: 12 },
  row: { flexDirection: "row", alignItems: "flex-start" },
  column: { gap: 12 },
  side: { width: 372 },
  fill: { flex: 1, minWidth: 0 },
  summaries: { flexDirection: "row", flexWrap: "wrap", gap: 12 },
});
