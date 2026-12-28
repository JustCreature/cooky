import { useState } from "react";
import { StyleSheet, Text, useWindowDimensions, View } from "react-native";

import { api, unwrap } from "../../api/client";
import { useData } from "../../api/useData";
import { color, phoneWidth, radius } from "../../theme";
import { Button, Note } from "../../ui/controls";
import { Pills } from "../../ui/Pills";
import { dayKey, useMinute } from "../../ui/time";
import { css } from "../../ui/web";
import { AddFoodSheet, type Meal } from "./AddFoodSheet";
import { DiaryCard } from "./DiaryCard";
import { GoalsSheet } from "./GoalsSheet";
import { MonthCard } from "./MonthCard";
import { NamesCard } from "./NamesCard";
import { formatDate, monthPeriod, type Person, trendPeriod } from "./stats";
import { SummaryCard } from "./SummaryCard";
import { TrendCard } from "./TrendCard";

export function MacrosScreen() {
  const { width } = useWindowDimensions();
  const roomy = width >= 900;
  const today = dayKey(useMinute());
  const [chosen, setChosen] = useState<string>();
  const date = chosen ?? today; // follows midnight until someone picks a day
  const [month, setMonth] = useState(`${today.slice(0, 7)}-01`);
  const [who, setWho] = useState<Person | "both">("person1");
  const [adding, setAdding] = useState<Meal>();
  const [editingGoals, setEditingGoals] = useState(false);

  // The calendar can show any month, while the trend and the streak belong to the chosen day.
  const period = trendPeriod(date);
  const household = useData("macros", () => unwrap(api.GET("/api/household")));
  const calendar = useData("macros", () => unwrap(api.GET("/api/macros/totals", { params: { query: monthPeriod(month) } })), month);
  const history = useData("macros", () => unwrap(api.GET("/api/macros/totals", { params: { query: period } })), period.from);
  const diary = useData("macros", () => unwrap(api.GET("/api/macros/diary", { params: { query: { date } } })), date);

  const error = household.error ?? calendar.error ?? history.error ?? diary.error;
  const problem = error === undefined ? null : <Note>{`Could not load the diary: ${error}`}</Note>;
  const [people, totals, past, entries] = [household.data, calendar.data, history.data, diary.data];
  if (!people || !totals || !past || !entries) return problem ?? <Note>Loading…</Note>;
  const shown = people.filter(({ person }) => who === "both" || person === who);
  const choose = (day: string) => {
    setChosen(day === today ? undefined : day);
    setMonth(`${day.slice(0, 7)}-01`);
  };
  return (
    <View style={styles.screen}>
      <View role="group" aria-label="Whose diary, and of which day" style={[styles.header, sticky]}>
        <View style={styles.heading}>
          <Text role="heading" style={styles.title}>Macros</Text>
          <Text style={styles.date}>{formatDate(date, { weekday: "long", month: "short", day: "numeric" })}</Text>
        </View>
        <Pills
          label="Person"
          options={[...people.map(({ person, display_name }) => ({ value: person, label: display_name })), { value: "both" as const, label: "Both" }]}
          value={who}
          onChange={setWho}
        />
        <Button label={width < phoneWidth ? "" : "Names & goals"} name="Names & goals" icon="person" onPress={() => setEditingGoals(true)} />
      </View>
      {problem}
      {people.some(({ has_name }) => !has_name) && <NamesCard people={people} />}
      <View style={[styles.columns, roomy && styles.row]}>
        <View style={[styles.column, roomy && styles.side]}>
          <MonthCard month={month} date={date} today={today} people={shown} totals={totals} onMonth={setMonth} onDate={choose} />
          {shown.map((person) => (
            <TrendCard key={person.person} person={person} totals={past} date={date} onDate={choose} />
          ))}
        </View>
        <View style={[styles.column, roomy && styles.fill]}>
          <View style={styles.summaries}>
            {shown.map((person) => (
              <SummaryCard key={person.person} person={person} entries={entries.filter((entry) => entry.person === person.person)} />
            ))}
          </View>
          <DiaryCard date={date} people={shown} everyone={people} entries={entries} onAdd={setAdding} />
        </View>
      </View>
      {adding && <AddFoodSheet date={date} meal={adding} people={people} person={who === "both" ? "person1" : who} onClose={() => setAdding(undefined)} />}
      {editingGoals && <GoalsSheet people={people} onClose={() => setEditingGoals(false)} />}
    </View>
  );
}

// Everything below belongs to this person and this day, so that has to stay in sight.
const sticky = css({ position: "sticky", top: 0, zIndex: 1 });

const styles = StyleSheet.create({
  screen: { gap: 12 },
  header: {
    flexDirection: "row",
    flexWrap: "wrap",
    alignItems: "center",
    gap: 10,
    paddingHorizontal: 16,
    paddingVertical: 8,
    backgroundColor: "#1b1815", // opaque, because the page moves behind it
    borderWidth: 1,
    borderColor: color.border,
    borderRadius: radius.card,
  },
  heading: { flexGrow: 1 },
  title: { color: color.text, fontSize: 22, fontWeight: "700" },
  date: { color: color.muted, fontSize: 14 },
  columns: { gap: 12 },
  row: { flexDirection: "row", alignItems: "flex-start" },
  column: { gap: 12 },
  side: { width: 372 },
  fill: { flex: 1, minWidth: 0 },
  summaries: { flexDirection: "row", flexWrap: "wrap", gap: 12 },
});
