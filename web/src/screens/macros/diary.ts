import { change, type Schemas } from "../../api/client";
import { showToast } from "../../ui/toast";
import { returned } from "./receipt";

/** Changes the diary, which the fridge follows, and says what went back there. */
export async function changeDiary(request: Parameters<typeof change<Schemas["Receipt"]>>[1]) {
  const back = returned(await change("macros fridge", request));
  if (back) showToast(back);
}
