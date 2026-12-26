# Kitchen Hub — Product Requirements, Architecture & Implementation Plan

> **Target Audience:** LLM Coding Agent & Product Owner\
> **Hardware Target:** Apple iPad 6th Gen (`1024×768` landscape, 2 GB RAM, iPadOS 17) + responsive support for smaller/larger screens (`~640px` to `1440px+`).\
> **Deployment:** Laptop first (Stage 0–3), then Raspberry Pi (Stage 4) as a single Go binary + standalone SQLite file.

---

## 1. Critical Review & Architectural Decisions

Every item below was evaluated against real-world iPadOS 17 (2 GB RAM) and API constraints:

| Topic | Decision | Rationale |
| :--- | :--- | :--- |
| **HTTPS from Day One** | **Adopted (Tailscale Serve)** | Plain `http://192.168.x.x` blocks `navigator.clipboard`, Screen Wake Lock, camera access, and Spotify OAuth redirects. Tailscale Serve provides valid `https://<host>.<tailnet>.ts.net` TLS with zero public exposure. |
| **Server-Owned Timers** | **Adopted** | iPadOS aggressively suspends background tabs on 2 GB RAM devices. Timers store `ends_at` (UTC) in SQLite; the frontend computes `ends_at - now`, and a Go background ticker sends a Telegram alert + SSE event when a timer finishes. |
| **Shopping List Table** | **Adopted (`shopping_items`)** | Required so Telegram commands like *"bought everything except lemon"* have concrete rows to check off and sync to the Virtual Fridge. |
| **Relational Ingredients** | **Adopted (`recipe_ingredients`)** | Replaces JSON ingredient blobs. Links recipes to `fridge_products` (nullable `product_id` for new items) and adds `grams_per_piece` for `pcs` items so macros and "cook from fridge" queries work cleanly in SQL. |
| **Fridge Stock Model** | **Adopted (`have / low / out`)** | Exact gram inventory fails in daily life. Fridge stock uses 3-state `have`, `low`, `out`. Exact grams are only logged *during cooking* (`session_ingredients.grams_used`) or in the Macros diary. Finishing a dish prompts a quick 1-tap "Mark any used items as Low/Out?" sheet instead of blind deduction. **Later extended by the owner:** products can also have an optional, editable quantity, and finishing a dish subtracts what was used. |
| **Telegram Security** | **Adopted (Strict Allowlist)** | Go middleware rejects any Telegram update whose `user_id` is not in `ALLOWED_TELEGRAM_USER_IDS` (only Partner A & Partner B). |
| **Gemini Cooking Assistant** | **Hybrid (In-App Drawer + Copy Fallback)** | Primary: Lightweight slide-over **"Ask Gemini"** drawer inside the app using the Google AI Studio API (saves RAM vs. Split View, works with messy hands). Secondary: **"Copy Prompt"** button for manual pasting into Gemini web/app. |
| **YouTube → Recipe** | **Direct Gemini URL Input** | Skip brittle transcript scrapers; pass public YouTube URLs directly to the Gemini API. |
| **Instagram Reels Playback** | **Local Video Cache + HTML5 Player** | Meta dropped embed thumbnails and blocks iframes. When a Reel URL (or forwarded video/screenshot+caption) arrives in Telegram, Go caches the MP4 locally (via `yt-dlp` when available, or direct Telegram video upload) and serves it in a fast HTML5 `<video>` player in the Media tab with big **Play/Pause, -5s, +5s, 0.75x/1x** buttons. |
| **Backups** | **Moved to Stage 0** | Automated safe SQLite snapshots (`VACUUM INTO`) uploaded via `rclone` to Google Drive from day one. |

---

## 2. Tech Stack & System Architecture

* **Backend:** Go (`1.23+`), `chi` router (or `net/http` stdlib), `modernc.org/sqlite` (pure Go driver, **standalone** `./data/kitchen.db` file on disk in WAL mode), `google.golang.org/genai` (Google AI Studio), Telegram long-polling bot (no webhooks/domain needed), Server-Sent Events (`/api/events`) for real-time iPad updates.
* **Frontend:** Expo (React Native + React Native Web, TypeScript). Exported as a lightweight static web bundle served by Go for iPad Safari/Chrome PWA; compilable to native iOS/Android later.
  * **Performance Rules:** No heavy animation libraries; Go resizes uploaded photos to lightweight WebP thumbnails (`<= 600px`); minimal DOM nodes.
* **Nutrition Waterfall (No FatSecret API):**
  1. **Open Food Facts API** (free barcode lookup, strong German/EU coverage: REWE, Edeka, Lidl, Aldi).
  2. **Gemini Vision Fallback** (Google AI Studio OCRs back-of-pack *Nährwerte* photo → structured JSON).
* **Household Context (Configurable in DB/Env):**
  * Location: Berlin, Germany (metric `g`/`ml`/`°C`, local supermarket awareness).
  * Members: 2 profiles (`me`, `wife`) with configurable daily calorie/macro goals and default meal split (`50/50`).
  * Dedicated kitchen accounts for Google, Spotify (Premium), and Instagram.

### Disk Layout

```text
./data/
├── kitchen.db                # Standalone SQLite database (WAL mode)
├── backups/                  # Daily VACUUM INTO snapshots for rclone -> Google Drive
├── uploads/                  # Resized WebP product & recipe images
├── media/                    # Cached Instagram Reel MP4s / thumbnails
└── memories/                 # Local text notes & photo library (deferred story source)
```

---

## 3. UI & Navigation Specification

### Persistent App Shell (Responsive `640px` – `1440px+`)

1. **Top Bar (Spotify Control Strip):**
   * Album art, track title, `Prev / Play-Pause / Next`, volume slider (auto-hides on narrow widths `< 720px`), Spotify Connect device switcher (e.g., `Living Room TV` / `iPad`), and connection indicator.
2. **Bottom Navigation Bar:**
   * **5 Tabs:** `Home` | `Cook` | `Fridge` | `Macros` | `Media`
   * **Far-Right Active Cooking Pill:** Visible whenever a `cooking_session` has `status = 'active'`. Shows dish name + live countdown/elapsed time. Tapping from any tab jumps directly to Active Cooking.
   * **Timer Alert Bubble:** Pops up directly above the Active Cooking pill when a server-owned timer finishes or approaches completion; tapping opens Active Cooking.

### Tab Specifications

#### 1. `Home` Tab

* Full-bleed daily background photo (Unsplash rotation initially; local photo + text library later) with dark gradient scrim for readability.
* Large clock, date, and local weather (Open-Meteo API, free, no key).
* **Memory of the Day Card:** Short fun story generated by Gemini from text entries first (and later local photo metadata + OCR text).
* **Today Calendar Card:** Local events in Stage 0–3; optional Google Calendar read-only sync in Stage 4.
* **Kitchen Tasks Card:** Checkable local tasks (also addable via Telegram).

#### 2. `Cook` Tab (Recipes List + Active Cooking)

* **Always-Accessible Recipe List:**
  * Displays a browseable list of all recipes with filter pills (`All`, `Planned`, `Cooked`, `Favorites`, and later `Under 20m`, `From Fridge`).
  * On wide/iPad landscape screens, users can toggle between the **Recipe Library Grid** and **Active Cooking** with one tap, or open a quick **Recipes Sidebar** while cooking so the recipe list is never buried.
  * Tapping any recipe opens its detail view with `Start Cooking` or `Resume Active Session`.
* **Detail & Active Cooking View:**
  * **View Mode Toggle:** Switch effortlessly between **Active Steps Mode** (focused step cards + timers + used products) and **Full Recipe Scroll Mode** (clean, uninterrupted scrollable view of the entire recipe + ingredients).
  * **Server-Owned Timers:** Total session elapsed stopwatch + per-step timers (`est_sec` vs `actual_sec`) with `-1m` / `+1m` adjustment buttons (in case you forgot to stop a timer).
  * **Gemini Controls:**
    * **`Ask Gemini` Button:** Opens a lightweight in-app slide-over chat drawer preloaded with the current recipe, active step, and fridge context.
    * **`Copy Prompt` Button:** Copies structured cooking prompt to clipboard (HTTPS-enabled).
  * **Used Products & 2-Person Macro Split:** Attach Virtual Fridge items with exact `grams_used` (or `pcs * grams_per_piece`), adjust the `You / Wife` split slider, and tap **Finish & Log Meal** (which logs directly into the Macros Diary for that day and offers a 1-tap `Low/Out` fridge status update).

#### 3. `Fridge` Tab (Virtual Kitchen)

* Searchable, filterable grid (`All`, `Have`, `Low`, `Out`, plus categories like `Produce`, `Pantry`, `Dairy`, `Protein`).
* Each product card shows thumbnail, macros per 100g, and a 3-state **`Have` / `Low` / `Out`** pill selector.
* **`+ Scan Product` Button:** Upload/capture barcode or nutrition label photo → Open Food Facts → Gemini Vision fallback → saves permanently to `fridge_products`.
* **Active Shopping List Sync:** Shows `shopping_items` synced with Telegram (*"bought everything except lemon"*).

#### 4. `Macros` Tab (FatSecret-Style Diary, Calendar & Analytics)

* **Person Switcher:** Toggle between **`You`**, **`Wife`**, or **`Both (Compare)`** at the top of the tab.
* **Interactive Calendar:**
  * Compact monthly/weekly calendar showing each day's status dot (green = on target, amber = under/close, red = over goal) and calorie total.
  * Tapping any date loads that exact day's food diary so you can review history or log past/future meals.
* **Daily Food Diary (Add & Remove):**
  * Entries grouped by meal slot: **`Breakfast`**, **`Lunch`**, **`Dinner`**, **`Snacks`**.
  * **`+ Add Food` button** per day/meal slot: pick from **Virtual Fridge products** (enter grams/pcs), **Cooked Recipes** (enter portion %), or **Quick Manual Entry** (name + kcal/P/F/C).
  * **1-Tap Remove (`✕`)** on any logged item to delete it from that day and immediately recalculate daily & weekly totals.
* **FatSecret-Style Analytics:**
  * **Daily Summary Ring/Header:** Goal, Consumed, and **Remaining kcal** (or Over).
  * **Macro Ratio Breakdown:** Visual stacked bar showing **Carbs % / Fat % / Protein %** of total calories (e.g., `C 46% · F 28% · P 26%`) alongside gram targets.
  * **7-Day / 30-Day Trend & Averages:** Daily calorie bar chart against goal line, 7-day average kcal, average protein, and days-on-target streak.

#### 5. `Media` Tab (YouTube + Instagram Reels)

* Top segmented toggle: **`YouTube`** | **`Instagram Reels`**.
* **YouTube Mode:** Embedded YouTube `iframe` player + Telegram-dropped video queue + **`Turn into Recipe`** button (sends YouTube URL directly to Gemini).
* **Instagram Reels Mode:** Fast native HTML5 `<video>` player for cached Reels with large kitchen-friendly **`-5s`**, **`Play/Pause`**, **`+5s`**, and **`0.75x / 1x`** controls + Telegram drops list + **`Turn into Recipe`** button.

---

## 4. Relational SQLite Schema (`./data/kitchen.db`)

```sql
PRAGMA journal_mode = WAL;
PRAGMA foreign_keys = ON;

CREATE TABLE household_profiles (
    person          TEXT PRIMARY KEY CHECK (person IN ('me', 'wife')),
    display_name    TEXT NOT NULL,
    kcal_goal       INTEGER NOT NULL DEFAULT 2000,
    protein_goal_g  INTEGER NOT NULL DEFAULT 120,
    fat_goal_g      INTEGER NOT NULL DEFAULT 65,
    carbs_goal_g    INTEGER NOT NULL DEFAULT 220
);

CREATE TABLE fridge_products (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    barcode         TEXT UNIQUE,
    name            TEXT NOT NULL,
    category        TEXT NOT NULL DEFAULT 'pantry',
    stock_status    TEXT NOT NULL DEFAULT 'have' CHECK (stock_status IN ('have', 'low', 'out')),
    default_unit    TEXT NOT NULL DEFAULT 'g' CHECK (default_unit IN ('g', 'ml', 'pcs')),
    grams_per_piece REAL, -- required when default_unit = 'pcs' for macro math
    kcal_100g       REAL NOT NULL DEFAULT 0,
    protein_100g    REAL NOT NULL DEFAULT 0,
    fat_100g        REAL NOT NULL DEFAULT 0,
    carbs_100g      REAL NOT NULL DEFAULT 0,
    source          TEXT NOT NULL DEFAULT 'manual', -- 'off' | 'gemini_vision' | 'manual'
    image_path      TEXT,
    updated_at      DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE recipes (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    title           TEXT NOT NULL,
    status          TEXT NOT NULL DEFAULT 'planned' CHECK (status IN ('planned', 'cooked')),
    is_favorite     INTEGER NOT NULL DEFAULT 0,
    source_url      TEXT,
    source_type     TEXT, -- 'telegram' | 'youtube' | 'instagram' | 'manual'
    image_path      TEXT,
    servings        INTEGER NOT NULL DEFAULT 2,
    est_total_sec   INTEGER NOT NULL DEFAULT 0,
    last_actual_sec INTEGER,
    steps_json      TEXT NOT NULL, -- [{step_num, text, est_timer_sec}]
    created_at      DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE recipe_ingredients (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    recipe_id       INTEGER NOT NULL REFERENCES recipes(id) ON DELETE CASCADE,
    product_id      INTEGER REFERENCES fridge_products(id) ON DELETE SET NULL,
    name            TEXT NOT NULL,
    amount          REAL NOT NULL,
    unit            TEXT NOT NULL DEFAULT 'g', -- 'g' | 'ml' | 'pcs' | 'tbsp' | 'tsp'
    store_category  TEXT NOT NULL DEFAULT 'pantry'
);

CREATE TABLE shopping_items (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    recipe_id       INTEGER REFERENCES recipes(id) ON DELETE SET NULL,
    product_id      INTEGER REFERENCES fridge_products(id) ON DELETE SET NULL,
    name            TEXT NOT NULL,
    quantity_text   TEXT,
    store_category  TEXT NOT NULL DEFAULT 'pantry',
    is_bought       INTEGER NOT NULL DEFAULT 0,
    created_at      DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE cooking_sessions (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    recipe_id       INTEGER NOT NULL REFERENCES recipes(id) ON DELETE CASCADE,
    status          TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'completed', 'abandoned')),
    started_at      DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    finished_at     DATETIME,
    actual_total_sec INTEGER
);

CREATE TABLE session_timers (
    id                   INTEGER PRIMARY KEY AUTOINCREMENT,
    session_id           INTEGER NOT NULL REFERENCES cooking_sessions(id) ON DELETE CASCADE,
    step_num             INTEGER NOT NULL,
    label                TEXT NOT NULL,
    est_sec              INTEGER NOT NULL,
    ends_at              DATETIME, -- UTC timestamp when timer expires (NULL if paused/not started)
    paused_remaining_sec INTEGER,
    actual_sec           INTEGER,  -- final recorded duration (adjustable via -1m/+1m)
    status               TEXT NOT NULL DEFAULT 'idle' CHECK (status IN ('idle', 'running', 'paused', 'done')),
    notified_telegram    INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE session_ingredients (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    session_id      INTEGER NOT NULL REFERENCES cooking_sessions(id) ON DELETE CASCADE,
    product_id      INTEGER REFERENCES fridge_products(id) ON DELETE SET NULL,
    name            TEXT NOT NULL,
    grams_used      REAL NOT NULL,
    kcal            REAL NOT NULL,
    protein         REAL NOT NULL,
    fat             REAL NOT NULL,
    carbs           REAL NOT NULL
);

CREATE TABLE macro_logs (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    log_date        TEXT NOT NULL, -- 'YYYY-MM-DD' for fast calendar queries
    person          TEXT NOT NULL CHECK (person IN ('me', 'wife')),
    meal_type       TEXT NOT NULL DEFAULT 'dinner' CHECK (meal_type IN ('breakfast', 'lunch', 'dinner', 'snack')),
    entry_name      TEXT NOT NULL,
    session_id      INTEGER REFERENCES cooking_sessions(id) ON DELETE SET NULL,
    product_id      INTEGER REFERENCES fridge_products(id) ON DELETE SET NULL,
    grams_or_portion TEXT, -- e.g. '55% split' or '150g'
    kcal            REAL NOT NULL,
    protein         REAL NOT NULL,
    fat             REAL NOT NULL,
    carbs           REAL NOT NULL,
    logged_at       DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX idx_macro_logs_date_person ON macro_logs(log_date, person);

CREATE TABLE media_drops (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    platform        TEXT NOT NULL CHECK (platform IN ('youtube', 'instagram', 'spotify')),
    url             TEXT NOT NULL,
    title           TEXT,
    caption         TEXT,
    local_video_path TEXT,
    thumbnail_path  TEXT,
    sender          TEXT NOT NULL,
    created_at      DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE home_items (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    type            TEXT NOT NULL CHECK (type IN ('calendar', 'task')),
    title           TEXT NOT NULL,
    due_at          DATETIME,
    is_completed    INTEGER NOT NULL DEFAULT 0,
    created_at      DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE memory_notes (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    source_type     TEXT NOT NULL DEFAULT 'text', -- 'text' | 'photo'
    content_text    TEXT NOT NULL,
    photo_path      TEXT,
    event_date      TEXT,
    created_at      DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);
```

---

## 5. Staged Roadmap & Implementation Plan

### Stage 0 — MVP & Core Foundation (Laptop + Tailscale HTTPS)

* **Infra & Security:**
  * Go project scaffold (`cmd/server`, `internal/db`, `internal/api`, `internal/bot`, `internal/ai`, `internal/timers`).
  * Standalone `./data/kitchen.db` with full schema migrations.
  * **Tailscale Serve** HTTPS setup (`tailscale serve https / http://127.0.0.1:8080`).
  * **Backup script from day one:** Go `/api/admin/backup` (or CLI command) running `VACUUM INTO` + `rclone` cronjob to Google Drive.
  * **Telegram Allowlist** middleware (`ALLOWED_TELEGRAM_USER_IDS`).
* **Core Loop:**
  * Expo Web app served by Go with responsive 5-tab shell + Top Spotify placeholder + Far-Right Active Cooking Pill + SSE live updates (`/api/events`).
  * **Home:** Clock, date, Open-Meteo weather, Unsplash daily photo, local Calendar & Tasks.
  * **Cook:** Always-accessible Recipe List (`Planned`/`Cooked`/`Favorites`), **Full Recipe Scroll / Active Steps toggle**, **server-owned timers** (`ends_at` in SQLite + Go Telegram alert on completion + `-1m/+1m` adjustment), **in-app `Ask Gemini` drawer**, and **`Copy Prompt`** button.
  * **Telegram Bot:** Text *"I want to cook ramen"* → Gemini generates localized recipe + populates `recipes`, `recipe_ingredients`, and `shopping_items` → pushes live to iPad.

### Stage 1 — Virtual Fridge, Product Scanner & Telegram Shopping Sync

* **Fridge Tab:** Product grid with `Have` / `Low` / `Out` controls, category filters, and active `shopping_items` list.
* **Product Scanner:** Upload/snap barcode or nutrition label photo → **Open Food Facts API** → **Gemini Vision Fallback** → saves to `fridge_products` (including `grams_per_piece` for `pcs` items).
* **Telegram Agentic Sync:** Text *"bought everything except lemon"* → Gemini function-calling updates `shopping_items.is_bought = 1` and sets corresponding `fridge_products.stock_status = 'have'` (leaving lemon as `out`/unbought), replying with a summary.

### Stage 2 — FatSecret-Style Macros Diary, Calendar & Smart Cooking History

* Attach Virtual Fridge items + exact grams inside Active Cooking (`session_ingredients`).
* **2-Person Split Slider** (`You / Wife`) logs directly into `macro_logs` for the selected `log_date` and `meal_type`.
* **Macros Tab:** Interactive calendar with daily status dots, per-day **Add Food** (from Fridge / Recipe / Manual) & **Remove (`✕`)** controls, meal-slot grouping (`Breakfast`/`Lunch`/`Dinner`/`Snacks`), and FatSecret-style analytics (Goal vs. Consumed vs. Remaining, C/F/P % ratio bar, 7-day averages & trend chart).
* **Finish & Log Meal** flow: records actual vs. estimated step/total times, and offers a 1-tap `Low/Out` status update for used fridge items.
* Smart queries: *"What can we cook in under 20 min?"* and *"What can we cook from `have` fridge items?"*.

### Stage 3 — Spotify Connect, Media Tab & Daily Memories

* **Top Spotify Bar:** Spotify OAuth (over Tailscale HTTPS) + Spotify Connect Web API (`Play/Pause`, `Prev/Next`, volume, TV device transfer).
* **Media Tab:**
  * **YouTube:** Embedded `iframe` player + **`Turn into Recipe`** (direct YouTube URL to Gemini API).
  * **Instagram Reels:** Telegram drop (URL via `yt-dlp` or forwarded video/screenshot+caption) → local MP4 served in HTML5 `<video>` player with **`-5s` / `Play-Pause` / `+5s` / `0.75x`** controls + **`Turn into Recipe`**.
* **Daily Memories (Text-First):** Load text notes into `memory_notes` → Gemini generates daily **Memory of the Day** card on Home.

### Stage 4 — Raspberry Pi Migration & Appliance Polish

* Cross-compile single Go ARM64 binary + `systemd` service on Raspberry Pi; copy `./data/` folder over.
* Optional Google Calendar read-only sync.
* Lock down iPad via 24/7 Screen Time Downtime + smart plug battery-saver schedule (20–80%).

### Stage 5 — Future Agentic Expansions

* **Photo + OCR Memories:** Bulk-load local photo library + OCR text from photos for richer Memory of the Day stories.
* **Supermarket Aisle Navigator:** Upload local Edeka/REWE aisle photos → Gemini builds store map and sorts `shopping_items` in walking order.
* **Wake-Word Voice Assistant:** Always-listening mic with configurable wake word to stop timers, advance steps, or ask Gemini hands-free.
* **Native Mobile App:** Compile the Expo codebase to native iOS/Android for shopping on the go.