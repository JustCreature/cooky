import { api, type Schemas, unwrap } from "../../api/client";
import { useData } from "../../api/useData";

/** The weather now, renewed every quarter of an hour. */
export function useWeather(now: Date): Schemas["Weather"] | undefined {
  const quarterHour = Math.floor(now.getTime() / 900_000);
  return useData("weather", () => unwrap(api.GET("/api/home/weather")), quarterHour).data;
}
