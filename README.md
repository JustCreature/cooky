# Kitchen Hub

A kitchen dashboard for an iPad: recipes, step-by-step cooking with timers, calendar and tasks,
with Gemini as sous-chef and Telegram as remote control.
One Go binary with a SQLite file; the screen is an Expo web app.

## Start

You need Go 1.26+, Node 24+ and Google Chrome (for the UI tests).

```bash
cp .env.example .env    # then fill in the keys you have; all of them are optional
make setup
make run                # http://127.0.0.1:8080
```

`make help` lists everything else. API documentation is at `/api/docs`.

## Telegram

1. Create a bot with [@BotFather](https://t.me/BotFather) and put the token into `TELEGRAM_BOT_TOKEN`.
2. Start the app and write anything to the bot. The log shows `ignored a telegram message` with your `user_id`.
3. Put both of your ids into `ALLOWED_TELEGRAM_USER_IDS`, separated by a comma, and restart. In the food diary, the first one is Person 1 and
   the second one Person 2.
4. Each of you sends `/start` once. Telegram does not let bots write first, so timer alerts need this.

Just write what you want: "I had two eggs and a döner", "The tofu has 150 kcal, not 178", "How much protein is left for today?",
"Pause the music". The assistant chooses what to do, and the app does it, calculates, and says what has changed. When something is not clear, it asks: "The lemon cake or the marble cake?" It also asks before it deletes
something, and answers ordinary questions, too. "We split a big döner 50/50" logs half of it for each of you. "I ate a chicken patty last week, the same amount for my dinner today" finds it in the diary, and
"copy yesterday's breakfast for both of us" takes all of that meal. It sees the last 10 messages of the chat; "read the last 30" gives it more.

The bot asks each of you once for your name. `/name Alex`, "call me Alex" or *Names & goals* on the Macros tab change it. There you also choose
what you want to reach every day: either calories, or grams of carbs, fat and protein, from which the app calculates the calories.

**Privacy:** for this, the last 500 messages of each chat are stored in the database, which is part of the backups. With every message, Gemini
gets the last ones, the fridge, the shopping list, today's calendar and today's food diary.

Send photos or a video and say what they are for. The assistant looks at them together with your text and the conversation: "We ate this for
breakfast, 50/50" goes into the diary with the values from the barcode or the nutrition table, "I want to cook this" becomes a recipe, and
"What is that?" gets an answer. It can also look at what you sent in the last half hour, so "you should have added that" works. When it does
not know what photos are for, it asks. Only links of YouTube videos and Instagram reels go to the Media tab. Videos in the chat can have up to 20 MB, because Telegram gives bots no larger files, and reels up to 100 MB.

The barcode says which product it is, and the nutrition table on the package what is in it. When Open Food Facts says something else than the table, the table counts, and the app shows that it is
less sure. Values that you have typed always stay.

What you ate from a package is subtracted from the fridge, if the fridge knows how much there was. A package that it did not know
is there afterwards with the rest, for example 340 ml after two large glasses of milk, or as *Out* when nobody knows what a package holds. The bot
says what is left, so that you can correct it. Dishes without a package, like a döner, are only in the diary.

Products show the front of the package, or the picture from Open Food Facts. All photos that you send are kept: tap the picture of a product to see them, tap again to read the label, and choose another main picture if you
like. The app never replaces a picture that you have chosen.

After shopping, write "I bought everything" and send photos of what you bought, as an album with that text or in the next
messages. Photograph the barcode, the nutrition table, or just the food; several products on one photo are fine. The bot looks up
barcodes in Open Food Facts, lets Gemini read the table or estimate, and puts everything into the fridge. For half an hour after a
purchase, photos need no text. `/fridge` as the caption always works. Say how many you bought: "add 2 packages". When a photo does not show how much is in a package, or how many pieces, the bot asks.

## The picture of the day

Tap the picture on the Home tab, between the cards, to see it without the app in front of it: only the time, the weather and the memory stay.
Another tap brings the app back. The picture also comes by itself when nobody has touched the screen for 3 minutes on the Home tab, or for
15 minutes on another one, and a tap leads back to where you were. It stays away while a dialog is open or a video plays, and on the other
tabs also while you cook. Black-and-white pictures are skipped.

There is a new picture every day. *Next picture* below the memory shows another one, and so does "show another picture" in Telegram or by voice.
It appears on all screens and stays until midnight.

The app cannot keep the iPad awake. For a screen that is always on, set *Settings → Display & Brightness → Auto-Lock* to *Never*.

## At the supermarket

Walk through your supermarket once and send the bot one photo per aisle with the caption `/aisle REWE`, or all of them as an
album in walking order. From then on `/list REWE` and the *REWE* button above the shopping list sort the list in walking order.
You can also add, move and delete aisles on the Fridge tab under *Stores*.

## Spotify

You need Spotify Premium.

1. Create an app at [developer.spotify.com/dashboard](https://developer.spotify.com/dashboard) and choose *Web API*.
2. Add the redirect URI `<PUBLIC_URL>/api/music/callback`. Spotify accepts only HTTPS addresses and `http://127.0.0.1`,
   so use the `https://….ts.net` address for the iPad.
3. Put `PUBLIC_URL` and `SPOTIFY_CLIENT_ID` into `.env`, restart, and press *Connect Spotify* in the top bar.

Spotify only lets accounts use your app that you have added. You as its owner are always allowed. For everybody else, also members of your family
plan, open the app in the dashboard and add their name and the email address of their Spotify account under *User Management*, up to five people.
Everybody uses the same client id. Kitchen Hub remembers who has signed in: tap the cover in the top bar to choose who plays, to add an account, or
to forget one. One account plays at a time.

Spotify ends a sign-in after six months; then choose the account again. The sign-ins are stored in
`data/spotify.json`, which is not part of the backups.

## Gemini models

Kitchen Hub asks the best model for the work first and goes down the list when one is overloaded, retired or has no requests left.
There are two ready-made sets of lists. Both files explain every choice:

- [`gemini-free.env`](internal/config/gemini-free.env) uses every model that a free key can use, also the older ones, because each has its own
  requests. This is the default.
- [`gemini-paid.env`](internal/config/gemini-paid.env) is for a paid key, which has enough requests for everything. Put `GEMINI_PLAN=paid` into `.env`
  and restart the app.

| | Setting | Used for | Free | Paid |
| --- | --- | --- | --- | --- |
| **Strong** | `GEMINI_STRONG_MODELS` | recipes, videos, photos, the chat, the memory of the day | Helium | Helium |
| **Fast** | `GEMINI_SPOKEN_MODELS` | questions by voice | 3 Flash | Helium |
| | `GEMINI_FAST_MODELS` | what a message is about, voice commands, the shopping list, one label | 3.5 Flash-Lite | 3.5 Flash-Lite |
| | `GEMINI_DECISION_MODELS` | which product something is, and whether somebody means the assistant | Decision 2 | Decision 2 |
| **Live** | `GEMINI_LIVE_MODELS` | the voice assistant, after a tap | Live 1 | Live 1 |
| | `GEMINI_LISTENING_MODELS` | the voice assistant, while it is always on | 4 Live | Live 1 |
| | `GEMINI_SPEECH_MODELS` | feedback as a recording | Transcribe 1 | Transcribe 1 |

To change one list, put it into `.env`, the first choice in front. It goes before the plan:
`GEMINI_SPOKEN_MODELS=gemini-helium,gemini-3-flash-preview`.

- **A slow model is not given up.** After a few seconds (longer for recipes and videos) the next one is asked as well, and the first answer counts.
- **The whole app remembers an overloaded model** and asks it last for ten minutes, and longer when it is still overloaded after that, up to two hours. Each try
  counts for its daily requests, also a refused one. Questions with more patience, such as recipes, may still ask a model that was only a bit slow.
- **Used-up requests come back** at midnight in California, 9:00 in Germany. Google says how long that takes, and until then nobody asks the model.
- **Before you leave the assistant on with a paid key,** set a spend cap in AI Studio: Google bills all of a conversation again with every turn.
- The log shows which model has answered (`gemini answered`) and which one rests (`asked last for a while`).

## Recipes

New recipes, their names and their ingredients are always in the language of the kitchen, also when a video or a message is in another one.
The assistant answers in it, too, by voice and in Telegram, whatever language you speak or write.
It is English until you choose another one with the button in the top bar (the two letters; on a phone it is on the Cook tab). There you also choose the name of the assistant. Buttons and menus stay in English.
Recipes only use goods that supermarkets in `COUNTRY` (Germany by default) sell. Products that you scan keep the name on their package.

A new recipe is only stored. Press **Plan** on the recipe, or tell the bot "plan it", to put what is not in the fridge on the shopping list.
**Take off the plan** removes it again, and so do cooking or deleting the recipe. The recipe itself stays.
The shopping list says what each item is for, joins the same item for several recipes, and shows only what you need for the recipes you pick.

**The page of a recipe** has its most important buttons in one row, and the others behind the three dots. The list, the ingredients and the steps scroll on their own.
Two arrows give you more room: one hides the list, the other everything above the buttons. This device remembers that. On a phone, the whole page scrolls instead.

**Changing a recipe:** choose *Edit* behind the three dots, or tell the assistant or the bot: "50 g more cream", "we fry the chicken instead", "add a step to rest the dough". That works
while you cook, too: the dish on the stove, its timers and the shopping list follow. The arrow back, or "undo that", takes the last change back, up to 20 times, and the other arrow brings it again.
What you have eaten stays in the diary as it was.

**Locking a recipe:** the lock in the row of buttons keeps a recipe that you are sure about as it is. Nobody can change or delete it then, neither you nor the assistant, and
only a tap on the lock opens it again. When you cook a locked recipe in another way, only this dish changes, and *Finish* can keep it as a new recipe.

**A dish in the diary** unfolds with a tap and shows what was in it. Tap a part to correct it: only for you, because you left the sauce, or for the whole
dish, because it was never in there. The second one is right for both of you and puts the food back into the fridge. *Portion* changes how much of the dish
you had, and *Open recipe* goes to its recipe, which none of this changes. The assistant and the bot do the same: "I did not eat the sauce", "there were only 400 g of chicken in it".
"At least 80 kcal, 3 of 5 ingredients unknown" means that the app does not know what a piece weighs, or the product. Tap the ingredient and enter its grams, or enter the weight of a piece in the fridge: the dish of today follows.

## Fiber

The cards show only carbs, fat and protein. The fiber is in the details: open a product, something in the diary, or a dish. The assistant also knows that of a whole day.

It comes from the nutrition table on the package, or from Open Food Facts. Many of them leave it out: then Gemini estimates what this food typically has, and the product
says "estimated". Type a better value into the product, and it stays.

What nobody knows never counts as 0: then a dish says "at least 18 g", and for how many calories the fiber is unknown. That is also the case for everything that you ate before the app
knew about fiber. The carbs do not include it, as on all European labels.

## Improvising

*New improvisation* on the Cook tab, or "let us improvise", is for cooking without a recipe. Say what you do and what you add, in any language and in your words:
"I fry 300 grams of chicken in a spoon of oil", "now two onions", "no, three". The assistant only answers "Noted", and you can type it as well.

- The ingredients appear in the list a moment later. Where nobody said how much, the amount stays empty until you say or type it. Nothing is guessed, and the calories always say what they are without.
- The dish gets a name from what you cook, until you type your own.
- Timers that you start meanwhile are written down by themselves. A stopwatch can tell you when it has got so far: "tell me after ten minutes".
- *Finish* is only a pause. It asks who ate how much, or *Nothing eaten yet*, and *Continue* goes on at any time. Improvisations have their own list on the Cook tab. Only one is on the stove: going on with another one, or cooking a recipe, pauses it.
- Correct what you like, also days later: "the salad had 50 g of cheese". The fridge and the food diary follow, and nothing is subtracted or logged twice.
- *Split or merge*, or "the salad is a separate dish", makes two dishes of one, or one of two. What each of you ate stays the same.
- *Write the recipe* makes clear steps of your notes, whenever you are ready. That is a recipe like any other. The improvisation stays, and *Write it again* brings later corrections into the recipe.

Only *Delete* on its page removes an improvisation. The assistant cannot do that. When Gemini does not answer, nothing gets lost: your notes stay, and are read or written later.

## One entry per product

Buying, scanning or typing something again restocks the product that is already in the fridge and sets it to *Have*; it never becomes a second
entry. The fridge recognises a product by its barcode, its name, or with the help of Gemini, so "eggs" are the "Bio-Eier (Alnatura)" that
you have. It remembers that name for the next time. A package with another barcode and another name, such as milk of another brand, is a product of its own.

A product can also have a quantity, in grams, millilitres or pieces. Enter it in the product form ("500 g", "1.5 l", "6"), or tell the bot
"300 g rice left". Without one, *Have / Low / Out* works as before.

**Pieces, grams or packages:** a product can know the size of its package, the pieces in it, and what one piece weighs. Two of them give the third: 400 g with 4 patties are
100 g each. Then you can enter any of them in the diary, in a recipe or while cooking: "2 pieces" shows "= 200 g, 406 kcal" before you save. Without a weight, the app offers only what it can calculate.

- **Cooking** takes away what you used when you finish the dish. Correct the amounts under *Used products* before that. At a quarter of
  a package the product becomes *Low*, at zero *Out*. Abandoned dishes take nothing.
- **Eating** something from the fridge takes it out when you log it in the diary, on the screen or with "I ate 100 g of the cheese". Remove the
  entry or change its portion, and the difference goes back. A döner from outside and a part of a cooked dish take nothing.
- **A recipe that you log without cooking it in the app** takes its ingredients out once for both of you. Remove the last entry, and they are back. For three days, leftovers of a dish that you
  did cook count as a part of that dish and take nothing.
- **Buying** adds what the shopping list or your message says ("2 l"), otherwise one package. The size of a package comes from the
  barcode, from the photo, or from you. When it is not known, the quantity becomes unknown instead of wrong.
- **Planning** a recipe puts only what is missing on the list: with 100 g at home, a recipe for 250 g asks for 150 g.
- A photo or a scan within half an hour after checking something off belongs to the same purchase and does not count twice.

## Feedback about the app

The speech bubble in the bottom bar takes notes about everything that does not work well or is missing. Type it, or tap and talk:
Gemini writes down what you say, and you can correct it before you save. In Telegram, send `/feedback the timer is too small`, or `/feedback`
alone and then a text or voice message. Below a screenshot it works as well, but only the words are stored.

It is only stored in the database, to plan work from it later. Below the form, you see what is still open and what was done last. *Done* marks an
entry, best with the link of the pull request that did it. The same from a terminal:

```bash
curl -s "localhost:8090/api/feedback?open=true"
curl -X PATCH localhost:8090/api/feedback/7 -H 'Content-Type: application/json' \
  -d '{"addressed": true, "pr_url": "https://github.com/JustCreature/cooky/pull/43"}'
```

## The journal

When something goes wrong, the journal says why: what you said and what the assistant understood, what it did and what came of it, which models were asked and how long
that took, the photos that you sent, and what you changed by hand afterwards.

`make journal DAY=2026-12-30 FROM=18:00 TO=19:30` prints it, and `make journal` alone prints today. It is in `data/journal`, only on this computer and not in the backups,
and is deleted after 90 days (`JOURNAL_DAYS`).

**While the assistant is always on, it also keeps what people say near the microphone without meaning the assistant,** to find out when it was wrong to stay silent. Tell everybody
at home. `JOURNAL_PRIVATE=false` in `.env` stops that, and `cooky journal forget-private` deletes the words that are there. There are no sound recordings.

## Timers

The stopwatch in the top bar opens the timers that do not belong to a recipe. As many as you like run at the same time, each with a short name:

- **A countdown** runs for the time you choose. When it is over, the kitchen screen beeps and Telegram writes to both of you. The timer turns red and
  counts the overtime until somebody taps on it. The timers of a recipe beep as well.
- **A stopwatch** counts up until you stop it.
- **Pause** keeps a timer for later, and **✕** or "remove the eggs" deletes it. **Prepare** makes a timer that waits until you start it. "Bring it back" undoes a mistake, and the time has counted on. Each of
  them also works by voice: "pause the eggs", "go on", "prepare three minutes for the tea".
- **"Tell me when one minute is left"** works for every timer, also those of a recipe: then the screen beeps twice, Telegram writes, and the assistant says it when it is on.

They are in one line above the bottom bar, on all tabs. They run on the server, so you can close the window, reload the page or use another device.
Timers without a name are called "Timer 1", "Timer 2" and so on, and "call the one with 20 minutes potatoes" renames one. "Remove all stopwatches" takes them off the
screen, while "stop" leaves their time there.

By voice and in Telegram: "10 minutes for the eggs", "two more minutes for the eggs", "how long do the potatoes need?", "stop the dough", or
"remind me in half an hour to turn the bread". Browsers play sounds only after the first tap on the page.

## Voice assistant

*Jay* in the top bar turns it on, and another tap turns it off. While it is on, it listens on all tabs, and the app works as usual. What it says
also appears in a small window above the bottom bar.

Talk in any language: "next step", "stop the timer", "two more minutes", "we need milk", "I had two eggs", "what is on today?", or a question
about cooking. The answers are always in the language of the kitchen. It understands what you refer to, and you can interrupt it. What takes a while, like logging a meal, goes on in the background while
you talk. ✕ in the window ends the current answer.

- **"Jay, …" always reaches the assistant.** Without the name, it reacts when it is sure that you mean it, and does nothing when it is not. So when you talk
  with each other, it stays silent, and nothing of that is shown or stored in the app. Choose another name with the language button on the Cook tab.
- **Say the names of food as you like**, in any language: "add lime cake to lunch" is the "Zitronenkuchen" from the fridge. Products keep the name of their package; what
  they are in other words is written down once, invisibly, and given to Gemini together with your recipes and what you often eat. When two things fit, it asks.
- **What leaves the kitchen:** as long as nobody talks, only the iPad listens. When it hears a voice, it connects with Gemini, until nobody has said anything
  for half a minute. So Google also hears what you say to each other near an assistant that is on. Turn it off when you do not want that.
- "Next step" never ends a timer that is still running: the broth simmers on while you hear what to do next.
- When Gemini cannot talk, the app records one sentence instead and reads the answer aloud with the voice of the iPad.

**The iPad asks for the microphone again and again?** It only keeps the permission while the microphone is in use. So leave the assistant on: then it asks
once after you have opened the app, also for recordings of feedback. The app on the Home Screen cannot store the permission for longer, but
Safari can: open the app in a tab, then *Page settings* in the address bar → *Website Settings* → *Microphone* → *Allow*.
The microphone needs HTTPS.

## Memories

Add memories on the Home screen, send `/memory …` to the bot (also as the caption of a photo), or load a whole library at once: put
photos, `.txt` files or a data export from Instagram into `data/memories`. [docs/memories.md](docs/memories.md) explains step by step
how to get them and what happens with them.

The same photo from two sources is one memory, a folder with your name says whose memories they are, and one JSON file can hold many texts.
Every other file becomes one memory; a name like `2024-07-31 beach.txt` sets the date. Without a text, Gemini describes the photo and reads the
writing on it. The date is the one that the camera saved in the file. Photos sent through Telegram come without it, and so do HEIC photos
and photos over 8 MB that are added on Home: type the date in there.

**Privacy:** Gemini gets the text of one memory a day to write the story, and once every photo that has no text. With a free key,
Google may use what you send to improve its products, and people may read it, so leave out what nobody else should see. In the EU, the UK and
Switzerland, the [terms](https://ai.google.dev/gemini-api/terms) rule that out for free keys as well.

## Keep it running

`make laptop-start` runs the app in the background on a Mac, and `make serve-https` publishes it to your
[Tailscale](https://tailscale.com) network. [docs/deployment.md](docs/deployment.md) explains this, the move to a
Raspberry Pi, and how to set up the iPad.

The app has no login: everyone in your tailnet can use it. Do not expose it to the internet.

## Google Calendar

In Google Calendar on a computer, open Settings → your calendar → *Integrate calendar* and copy the
**Secret address in iCal format** into `CALENDAR_URLS`. Events of today appear on Home, read-only, within ten minutes.
Treat the address like a password; Google can reset it on the same page.

## Backups

Kitchen Hub backs itself up every night at 03:30, on the Mac and on the Raspberry Pi. `make backup` does it now.
It writes a snapshot of the database to `data/backups`, which keeps the newest 14.

To copy the backups, photos, videos and memories to Google Drive as well, install and configure [rclone](https://rclone.org/drive/)
and set `RCLONE_REMOTE`. Nothing is ever deleted there. A video takes up to 100 MB, most take a few.

## Development

See [development-approach.md](development-approach.md).
