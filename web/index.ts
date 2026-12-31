import { registerRootComponent } from "expo";

import { App } from "./src/App";
import { keepPageInPlace } from "./src/ui/inPlace";

keepPageInPlace();
registerRootComponent(App);
