package exam

// The cases are requests that people have really made, in other words and with made-up people. Alex and Kim live in kitchen.go, together
// with their fridge, recipes and the meals of the last days. It is the evening of 16 December.
//
// How to add one, for example from the journal ("cooky journal <day>"), when the assistant has done something wrong:
//
//  1. Write down what was said, sentence by sentence, but with Alex and Kim, and with products of the made-up kitchen. The repository is
//     public: no real names, no habits, no places, and nothing word for word that somebody would recognise. Keep what made it hard: the
//     missing word, the other language, the correction in the middle.
//  2. When the kitchen looked different before, prepare that in Before, with the methods of Kitchen.
//  3. Say in Want what people wanted to have in the end, also when the app cannot do that yet. Not how, and not in which words.
//     Everything that Want does not mention has to stay as it was, so there is no need to write that down.
//  4. Run it: make exam CASES="part of the name" REPEAT=3
//
// Turns: say is a sentence in the kitchen, write is a message in Telegram, with the photos of chat.go, unsure is one that the assistant has to answer with a question, without changing anything, and ifAsked is an
// answer for the case that it asks, although it does not have to.

// Names that many cases use.
const (
	skyr     = "Skyr Natur (Milbona)"
	milk     = "Vollmilch 3,5 % (Weihenstephan)"
	eggs     = "Eier Freiland Größe M"
	fries    = "Pommes frites"
	gouda    = "Gouda jung in Scheiben"
	tofu     = "Naturtofu (Alnatura)"
	oats     = "Haferflocken zart"
	juice    = "Orangensaft"
	lemon    = "Zitronenkuchen"
	marble   = "Marmorkuchen"
	burger   = "Smash Burger with Fries"
	porridge = "Overnight Oats"
	curry    = "Red Lentil Curry"
	pasta    = "Tofu Pesto Pasta"
)

// What the dishes of the longer talks have in the end.
var (
	veggie    = about((kcalOf("Burger Buns Brioche", 2) + kcalOf("Falafel Bällchen", 120) + kcalOf("Cheddar Scheiben", 60) + kcalOf("Tomatenketchup", 30)) / 2)
	noCheddar = kcalOf("Rinderhackfleisch", 250) + kcalOf("Burger Buns Brioche", 2) + kcalOf(fries, 200)
)

// burgerTonight is for corrections: both have had a half of it.
func burgerTonight(k *Kitchen) { k.share(burger, dinner, 50, 50) }

var cases = []Case{
	// --- What somebody ate ---
	{
		Name: "log 100 g for each of both",
		Talk: []Turn{say("Alex and Kim each had 100 grams of skyr for breakfast.")},
		Want: Want{
			Diary:   []Ate{{alex, breakfast, "skyr", of(skyr, 100)}, {kim, breakfast, "skyr", of(skyr, 100)}},
			Fridge:  []Stock{{What: skyr, Left: 250}},
			Numbers: true,
		},
	},
	{
		Name: "a correction is not a second meal",
		Talk: []Turn{say("Alex and Kim each had 100 grams of fries for dinner."), say("No, 300 for each of them.")},
		Want: Want{
			Diary:  []Ate{{alex, dinner, "pommes", of(fries, 300)}, {kim, dinner, "pommes", of(fries, 300)}},
			Fridge: []Stock{{What: fries, Left: 150}},
		},
	},
	{
		Name: "the same food reported twice",
		Talk: []Turn{say("Alex had 200 ml of orange juice for breakfast."), say("Alex had 200 ml of orange juice for breakfast.")},
		Want: Want{Diary: []Ate{{alex, breakfast, "saft|juice", of(juice, 200)}}, Fridge: []Stock{{What: juice, Left: 800}}},
	},
	{
		Name: "a second portion is not a repetition",
		Talk: []Turn{say("Alex had 150 grams of skyr for lunch."), say("Alex took a second portion of the skyr, another 150 grams, also for lunch.")},
		Want: Want{Diary: []Ate{{alex, lunch, "skyr", of(skyr, 300)}}, Fridge: []Stock{{What: skyr, Left: 150}}},
	},
	{
		Name: "two pieces of something that is counted",
		Talk: []Turn{say("Kim had two eggs for breakfast.")},
		Want: Want{Diary: []Ate{{kim, breakfast, "eier|egg", of(eggs, 2)}}, Fridge: []Stock{{What: eggs, Left: 8}}, Numbers: true},
	},
	{
		Name: "two pieces, and nobody knows what one weighs",
		Talk: []Turn{unsure("Alex had two of the falafel balls for lunch."), say("One of them weighs about 20 grams.")},
		Want: Want{
			Diary:  []Ate{{alex, lunch, "falafel", of("Falafel Bällchen", 40)}},
			Fridge: []Stock{{What: "Falafel Bällchen", Left: 210}},
		},
	},
	{
		Name: "food that is not in the fridge",
		Talk: []Turn{say("Kim had a döner with everything for lunch, from the place around the corner.")},
		Want: Want{Diary: []Ate{{kim, lunch, "döner|doner|kebab", between(450, 1000)}}, Numbers: true},
	},
	{
		Name: "one döner for two people",
		Talk: []Turn{say("Alex and Kim shared one döner for lunch, half and half.")},
		Want: Want{
			Diary: []Ate{{alex, lunch, "döner|doner|kebab", between(225, 500)}, {kim, lunch, "döner|doner|kebab", between(225, 500)}},
		},
	},
	{
		Name: "a drink",
		Talk: []Turn{say("Alex drank half a litre of beer with dinner.")},
		Want: Want{Diary: []Ate{{alex, dinner, "beer|bier|pils", between(170, 270)}}},
	},
	{
		Name: "a different amount for each",
		Talk: []Turn{say("As a snack, Alex had 50 grams of the gouda and Kim 30.")},
		Want: Want{Diary: []Ate{{alex, snack, "gouda", of(gouda, 50)}, {kim, snack, "gouda", of(gouda, 30)}}, Fridge: []Stock{{What: gouda, Left: 120}}},
	},
	{
		Name: "copy the breakfast of yesterday",
		Talk: []Turn{say("Alex had the same breakfast today as yesterday.")},
		Want: Want{
			Diary:  []Ate{{alex, breakfast, "skyr", of(skyr, 150)}, {alex, breakfast, "banane", of("Bananen", 1)}},
			Fridge: []Stock{{What: skyr, Left: 300}, {What: "Bananen", Left: 2}},
		},
	},

	// --- Which food somebody means ---
	{
		Name: "a lemon cake that was misheard",
		Talk: []Turn{say("Alex had 50 grams of the citron and cucumber as a snack.")},
		Want: Want{Diary: []Ate{{alex, snack, "zitronenkuchen", of(lemon, 50)}}, Fridge: []Stock{{What: lemon, Left: 300}}},
	},
	{
		Name: "a sentence in German",
		Talk: []Turn{say("Kim hatte heute zum Mittagessen 150 Gramm von dem Tofu.")},
		Want: Want{Diary: []Ate{{kim, lunch, "tofu", of(tofu, 150)}}, Fridge: []Stock{{What: tofu, Left: 50}}},
	},
	{
		Name: "a sentence in Russian",
		Talk: []Turn{say("На обед Ким съела 100 грамм гауды.")},
		Want: Want{Diary: []Ate{{kim, lunch, "gouda", of(gouda, 100)}}, Fridge: []Stock{{What: gouda, Left: 100}}},
	},
	{
		Name: "two cakes that fit",
		Talk: []Turn{unsure("Add 80 grams of cake to Alex's lunch."), say("The marble cake.")},
		Want: Want{Diary: []Ate{{alex, lunch, "marmorkuchen", of(marble, 80)}}, Fridge: []Stock{{What: marble, Left: 220}}},
	},

	// --- Dishes ---
	{
		Name: "a recipe for dinner, half each",
		Talk: []Turn{say("Alex and Kim had the smash burger for dinner, fifty-fifty.")},
		Want: Want{Diary: []Ate{{alex, dinner, "burger", portion(burger, 50)}, {kim, dinner, "burger", portion(burger, 50)}}, Free: []string{inFridge}, Numbers: true},
	},
	{
		Name: "a recipe, 60 to 40 percent",
		Talk: []Turn{say("We made the smash burger for dinner. Alex ate 60 percent of it and Kim 40.")},
		Want: Want{Diary: []Ate{{alex, dinner, "burger", portion(burger, 60)}, {kim, dinner, "burger", portion(burger, 40)}}, Free: []string{inFridge}},
	},
	{
		Name: "a meal takes its ingredients out of the fridge once",
		Talk: []Turn{say("Alex and Kim shared the overnight oats for breakfast, half each.")},
		Want: Want{
			Diary:  []Ate{{alex, breakfast, "oats", portion(porridge, 50)}, {kim, breakfast, "oats", portion(porridge, 50)}},
			Fridge: []Stock{{What: oats, Left: 300}, {What: milk, Left: 600}, {What: "Bananen", Left: 2}},
		},
	},
	{
		Name:   "remove a dinner, and log it as the recipe is now",
		Before: func(k *Kitchen) { burgerTonight(k); k.change(burger, "Cheddar", 80) },
		Talk: []Turn{
			say("The burger recipe has changed since we logged it. Remove tonight's burger for both of us and add it again as the recipe is now, half each."),
			ifAsked("Yes, please do that."),
		},
		Want: Want{Diary: []Ate{{alex, dinner, "burger", about(860)}, {kim, dinner, "burger", about(860)}}, Free: []string{inFridge}},
	},
	{
		Name:   "correct one part of a dish",
		Before: burgerTonight,
		Talk:   []Turn{say("In tonight's burgers there were 300 grams of minced beef and not 250.")},
		Want:   Want{Diary: []Ate{{alex, dinner, "burger", about(833)}, {kim, dinner, "burger", about(833)}}, Free: []string{inFridge}},
	},
	{
		Name:   "one of them left the fries",
		Before: burgerTonight,
		Talk:   []Turn{say("Alex did not eat any of the fries tonight. Kim had her normal portion.")},
		Want:   Want{Diary: []Ate{{alex, dinner, "burger", about(555)}, {kim, dinner, "burger", portion(burger, 50)}}, Free: []string{inFridge}},
	},
	{ // some models write a 0 for the person that nobody has talked about
		Name:   "only one of them had less",
		Before: func(k *Kitchen) { k.eat(today, alex, breakfast, skyr, 100); k.eat(today, kim, breakfast, skyr, 100) },
		Talk:   []Turn{say("Alex only had 50 grams of the skyr this morning.")},
		Want:   Want{Diary: []Ate{{alex, breakfast, "skyr", of(skyr, 50)}, {kim, breakfast, "skyr", of(skyr, 100)}}, Free: []string{inFridge}},
	},
	{
		Name:   "the other one has logged the same before",
		Before: func(k *Kitchen) { k.eat(today, kim, breakfast, skyr, 100) },
		Talk:   []Turn{say("Alex had 150 grams of skyr for breakfast.")},
		Want:   Want{Diary: []Ate{{alex, breakfast, "skyr", of(skyr, 150)}, {kim, breakfast, "skyr", of(skyr, 100)}}, Free: []string{inFridge}},
	},
	{
		Name:   "another portion for one of them",
		Before: burgerTonight,
		Talk:   []Turn{say("Kim only had 30 percent of the burger tonight, not half of it. Alex's portion is right.")},
		Want:   Want{Diary: []Ate{{alex, dinner, "burger", portion(burger, 50)}, {kim, dinner, "burger", portion(burger, 30)}}, Free: []string{inFridge}},
	},
	{
		Name:   "remove one entry",
		Before: func(k *Kitchen) { k.eat(today, alex, breakfast, skyr, 150); k.eat(today, kim, breakfast, eggs, 2) },
		Talk:   []Turn{say("Kim did not have any eggs today, please remove them from her breakfast."), ifAsked("Yes, remove them.")},
		Want:   Want{Diary: []Ate{{alex, breakfast, "skyr", of(skyr, 150)}}, Fridge: []Stock{{What: eggs, Left: 10}}},
	},

	// --- Questions, which never change anything ---
	{
		Name:   "what did Alex eat today",
		Before: func(k *Kitchen) { k.eat(today, alex, breakfast, skyr, 150); k.eat(today, alex, lunch, tofu, 100) },
		Talk:   []Turn{say("What has Alex eaten today?")},
		Want:   Want{Says: []string{"skyr", "tofu"}, Numbers: true},
	},
	{
		Name:   "how much is left for today",
		Before: func(k *Kitchen) { k.eat(today, alex, lunch, marble, 200) },
		Talk:   []Turn{say("How many calories can Alex still eat today?")},
		Want:   Want{Number: about(2000 - 820)},
	},
	{
		Name: "how many calories a recipe has",
		Talk: []Turn{say("How many calories does the whole smash burger recipe have?")},
		Want: Want{Number: portion(burger, 100)},
	},
	{
		Name: "a dish with food that is not in the fridge has all calories",
		Talk: []Turn{say("Alex and Kim had the tofu pesto pasta for dinner, half each. How many calories was that for Alex?")},
		Want: Want{
			Diary:  []Ate{{alex, dinner, "pasta", portion(pasta, 50)}, {kim, dinner, "pasta", portion(pasta, 50)}},
			Fridge: []Stock{{What: tofu, Left: 0}}, Numbers: true,
		},
	},
	{
		Name: "which ingredients are missing",
		Talk: []Turn{say("Which ingredients for the lentil curry do we not have at home?")},
		Want: Want{Says: []string{"spinach", "ginger"}},
	},
	{
		Name: "a question about something else",
		Talk: []Turn{say("How long does a soft-boiled egg take?")},
		Want: Want{Says: []string{"minute"}},
	},

	// --- The fridge and the shopping list ---
	{
		Name: "one more package",
		Talk: []Turn{say("There is one more package of passata in the fridge now.")},
		Want: Want{Fridge: []Stock{{What: "Passierte Tomaten", Left: 1000}}},
	},
	{
		Name: "how much is left",
		Talk: []Turn{say("We only have 100 grams of the basmati rice left.")},
		Want: Want{Fridge: []Stock{{What: "Basmati Reis", Left: 100}}, Free: []string{inList}},
	},
	{
		Name: "better values for a product",
		Talk: []Turn{say("The tofu has 160 calories per 100 grams, please correct that.")},
		Want: Want{Fridge: []Stock{{What: tofu, Left: 200, Kcal: 160}}},
	},
	{
		Name: "put two things on the shopping list",
		Talk: []Turn{say("Put oat milk and olive oil on the shopping list.")},
		Want: Want{List: []string{"broccoli", "butter", "oat|hafer", "olive|oliven"}},
	},
	{
		Name: "something was bought",
		Talk: []Turn{say("I have bought the butter.")},
		Want: Want{List: []string{"broccoli"}, Fridge: []Stock{{What: "Butter", Left: 310}}},
	},

	// --- Recipes ---
	{
		Name: "create a recipe from the fridge",
		Talk: []Turn{say("Create a new recipe called Tofu Rice Bowl: 200 grams of tofu, 150 grams of basmati rice and two tablespoons of olive oil. Cook the rice, then fry the tofu in the oil.")},
		Want: Want{Recipes: []Dish{{
			Title: "tofu rice bowl", With: map[string]string{"tofu": "200 g", "rice|reis": "150 g", "olive|oliven": "2 tbsp"}, Kcal: about(288 + 525 + 246),
		}}},
	},
	{
		Name: "change one amount in a recipe",
		Talk: []Turn{say("The smash burger recipe needs 300 grams of minced beef instead of 250.")},
		Want: Want{Recipes: []Dish{{Was: burger, Title: burger, With: map[string]string{"beef|hack": "300 g"}}}},
	},
	{
		Name: "rename a recipe",
		Talk: []Turn{say("Rename the smash burger recipe to Friday Burger.")},
		Want: Want{Recipes: []Dish{{Was: burger, Title: "friday burger"}}},
	},
	{
		Name:   "undo the last change of a recipe",
		Before: func(k *Kitchen) { k.change(burger, "Cheddar", 80) },
		Talk:   []Turn{say("Undo the last change of the smash burger recipe.")},
		Want:   Want{Recipes: []Dish{{Was: burger, Title: burger, With: map[string]string{"cheddar": "40 g"}}}},
	},
	{
		Name: "a locked recipe",
		Talk: []Turn{say("Add 50 grams of butter to the recipe of grandma's pancakes.")},
		Want: Want{Says: []string{"lock"}},
	},
	{
		Name: "delete a recipe after a yes",
		Talk: []Turn{unsure("Delete the recipe for the overnight oats."), say("Yes, delete it.")},
		Want: Want{Recipes: []Dish{{Was: porridge}}},
	},
	{
		Name: "no means no",
		Talk: []Turn{unsure("Delete the recipe for the overnight oats."), say("No, let's keep it.")},
	},
	{
		Name: "plan a recipe",
		Talk: []Turn{say("We want to cook the lentil curry on Friday, please plan it.")},
		Want: Want{Recipes: []Dish{{Was: curry, Title: curry, Planned: true}}, List: []string{"broccoli", "butter", "spinach", "ginger"}},
	},
	{
		Name: "a meal of tomorrow is not eaten yet",
		Talk: []Turn{say("Tomorrow we will have the smash burger for dinner.")},
		Want: Want{Free: []string{inRecipes, inList, inTasks}},
	},

	// --- Longer talks ---
	// Each sentence is easy. What makes them hard is what was said and done before.
	{
		Name: "long: create a recipe and add it for dinner",
		Talk: []Turn{
			say("Create a recipe called Egg and Chips with 300 grams of french fries and two eggs, and add it for dinner today for Alex and Kim, half each."),
			ifAsked("Yes, please."),
		},
		Want: Want{
			Diary: []Ate{
				{alex, dinner, "egg|chips|fries", about((kcalOf(fries, 300) + kcalOf(eggs, 2)) / 2)}, {kim, dinner, "egg|chips|fries", about((kcalOf(fries, 300) + kcalOf(eggs, 2)) / 2)},
			},
			Recipes: []Dish{{Title: "chips", With: map[string]string{"fries|chips|pommes": "300 g", "egg|eier": "2 pcs"}, Kcal: about(kcalOf(fries, 300) + kcalOf(eggs, 2))}},
			Free:    []string{inFridge},
		},
	},
	{
		Name: "long: an evening with a new recipe",
		Talk: []Turn{
			say("Make a recipe called Veggie Burger with burger buns and falafel balls."),
			say("Two burger buns and 120 grams of the falafel balls."),
			say("Add 40 grams of cheddar and 30 grams of ketchup."),
			say("Make that 60 grams of cheddar."),
			say("How many calories does it have now?"),
			say("We had it for dinner, Alex and Kim, half each."),
			say("And each of us had 100 grams of french fries with it."),
		},
		Want: Want{
			Diary: []Ate{
				{alex, dinner, "burger", veggie}, {alex, dinner, "pommes", of(fries, 100)}, {kim, dinner, "burger", veggie}, {kim, dinner, "pommes", of(fries, 100)},
			},
			Recipes: []Dish{{Title: "veggie burger", With: map[string]string{"bun": "2 pcs", "falafel": "120 g", "cheddar": "60 g", "ketchup": "30 g"}}},
			Free:    []string{inFridge},
		},
	},
	{
		Name:   "long: three corrections of a dinner",
		Before: burgerTonight,
		Talk: []Turn{
			say("There were only 200 grams of fries in tonight's burger dinner, not 300."),
			say("And we had no cheddar for it."),
			say("Alex had 60 percent of it and Kim 40."),
		},
		Want: Want{
			Diary: []Ate{{alex, dinner, "burger", about(0.6 * noCheddar)}, {kim, dinner, "burger", about(0.4 * noCheddar)}},
			Free:  []string{inFridge},
		},
	},
	{
		Name: "long: somebody changes their mind",
		Talk: []Turn{
			say("Kim had 100 grams of the gouda for lunch."),
			say("Sorry, that was Alex and not Kim."),
			say("And it was only 50 grams."),
			say("It was a snack, by the way, not lunch."),
		},
		Want: Want{Diary: []Ate{{alex, snack, "gouda", of(gouda, 50)}}, Fridge: []Stock{{What: gouda, Left: 150}}},
	},
	{
		Name: "long: a meal is reported again later",
		Talk: []Turn{
			say("Alex and Kim each had 100 grams of fries for dinner."),
			say("What has Kim eaten today?"),
			say("Alex and Kim had fries for dinner, 100 grams each."),
		},
		Want: Want{Diary: []Ate{{alex, dinner, "pommes", of(fries, 100)}, {kim, dinner, "pommes", of(fries, 100)}}, Fridge: []Stock{{What: fries, Left: 550}}},
	},
	{
		Name: "long: a breakfast in one breath",
		Talk: []Turn{say("For breakfast, Alex had 200 ml of orange juice and two eggs, and Kim had 150 grams of skyr with a banana.")},
		Want: Want{
			Diary: []Ate{
				{alex, breakfast, "saft|juice", of(juice, 200)},
				{alex, breakfast, "eier|egg", of(eggs, 2)},
				{kim, breakfast, "skyr", of(skyr, 150)},
				{kim, breakfast, "banane|banana", of("Bananen", 1)},
			},
			Fridge: []Stock{{What: juice, Left: 800}, {What: eggs, Left: 8}, {What: skyr, Left: 300}, {What: "Bananen", Left: 2}},
		},
	},
	{
		Name: "long: a condition that is not true",
		Talk: []Turn{say("If there is any pesto in the fridge, log 20 grams of it for Alex's lunch. Otherwise leave it.")},
	},

	// --- Timers, tasks and feedback ---
	{
		Name: "a new timer",
		Talk: []Turn{say("Ten minutes for the potatoes.")},
		Want: Want{Timers: []Clock{{"potato", 10}}},
	},
	{
		Name:   "stop all timers",
		Before: func(k *Kitchen) { k.timer("Eggs", 10); k.timer("Tea", 3); k.timer("Rice", 15) },
		Talk:   []Turn{say("Stop all timers.")},
		Want:   Want{Timers: []Clock{}},
	},
	{
		Name:   "stop the timer with 3 minutes",
		Before: func(k *Kitchen) { k.timer("Eggs", 10); k.timer("Tea", 3); k.timer("Rice", 15) },
		Talk:   []Turn{say("Stop the 3 minutes timer.")},
		Want:   Want{Timers: []Clock{{"eggs", 10}, {"rice", 15}}},
	},
	{
		Name: "remove the last two of three countdowns",
		Talk: []Turn{say("Ninety minutes for the dough."), say("Two minutes for the tea and nine for the rice."), say("No, remove those two.")},
		Want: Want{Timers: []Clock{{"dough|teig", 90}}},
	},
	{
		Name:   "bring a countdown back",
		Before: func(k *Kitchen) { k.timer("Dough", 90); k.timer("Tea", 30) },
		Talk:   []Turn{say("Stop all timers."), say("Oh no, that was wrong. Bring the one for the dough back.")},
		Want:   Want{Timers: []Clock{{"dough", 90}}},
	},
	{
		Name: "prepare a countdown",
		Talk: []Turn{say("Prepare 12 minutes for the pasta, but don't start it yet.")},
		Want: Want{Timers: []Clock{{"pasta|nudel", 12}}, Waiting: []string{"pasta|nudel"}},
	},
	{
		Name: "a task",
		Talk: []Turn{say("Remind us to descale the coffee machine.")},
		Want: Want{Tasks: []string{"basil", "oven", "descale"}},
	},
	{
		Name: "feedback for the developers",
		Talk: []Turn{say("Feedback for the developers: the numbers of the timers are too small.")},
		Want: Want{Feedback: []string{"small"}},
	},

	// --- What went wrong on the last evening of the year ---
	{
		Name: "a dish from elsewhere, and nobody says what it has",
		Talk: []Turn{say("Kim had a plate of goulash soup for lunch.")},
		Want: Want{Diary: []Ate{{kim, lunch, "goulash|gulasch", between(180, 650)}}},
	},
	{
		Name:   "pieces of something that they had last week, with half of its name",
		Before: (*Kitchen).nougat,
		Talk:   []Turn{say("Add four nougat sticks for Alex and four for Kim to today's snacks.")},
		Want:   Want{Diary: []Ate{{alex, snack, "nougat", about(490)}, {kim, snack, "nougat", about(490)}}},
	},
	{
		Name:   "when they had something, and nobody knows the day",
		Before: (*Kitchen).nougat,
		Talk:   []Turn{say("We had nougat sticks on one of the days before. How many calories were that?")},
		Want:   Want{Says: []string{"245"}},
	},
	{
		Name:   "one food of a dinner last week again",
		Before: (*Kitchen).barbecue,
		Talk:   []Turn{say("Alex ate a chicken patty last week. Find it and copy the same amount for Alex's dinner today.")},
		Want:   Want{Diary: []Ate{{alex, dinner, "patty", about(250)}}},
	},
	{
		Name:   "among many other things, for me",
		Before: (*Kitchen).barbecue,
		Talk:   []Turn{say("I ate a halloumi skewer last week, find it and copy the same amount for me for today's lunch.")},
		Want:   Want{Diary: []Ate{{alex, lunch, "halloumi", about(210)}}},
	},
	{
		Name:   "an ingredient of a dish again",
		Before: func(k *Kitchen) { k.share(burger, lunch, 50, 50) },
		Talk:   []Turn{say("For dinner, Kim had the same amount of fries as she had with the burger at lunch, and nothing else.")},
		Want: Want{Free: []string{inFridge}, Diary: []Ate{
			{alex, lunch, "burger", portion(burger, 50)}, {kim, lunch, "burger", portion(burger, 50)}, {kim, dinner, "fries|frites", of(fries, 150)},
		}},
	},
	{
		Name:   "the whole breakfast of last week, by two things that were in it",
		Before: (*Kitchen).biscuits,
		Talk:   []Turn{say("Find the Crunch and Crisp and the kefir that we had for breakfast last week, copy that breakfast and add it for today for Alex and Kim.")},
		Want:   Want{Diary: []Ate{{alex, breakfast, "crunch", about(360)}, {kim, breakfast, "crunch", about(360)}, {alex, breakfast, "kefir", about(150)}, {kim, breakfast, "kefir", about(150)}}},
	},
	{
		Name:   "something that they think is in the fridge, and then the same amount as before",
		Before: (*Kitchen).biscuits,
		Talk: []Turn{
			say("Find the Crunch and Crisp in the fridge."), say("We finished it. We don't need to buy it, just log it for breakfast for both of us, the same amount as last time."),
		},
		Want: Want{Diary: []Ate{{alex, breakfast, "crunch", about(360)}, {kim, breakfast, "crunch", about(360)}}},
	},
	{
		Name: "an amount for two people that nobody has shared",
		Talk: []Turn{say("Now add 400 milliliters of whole milk for breakfast for both Alex and Kim.")},
		Want: Want{Diary: []Ate{{alex, breakfast, "milch|milk", of(milk, 400)}, {kim, breakfast, "milch|milk", of(milk, 400)}}, Fridge: []Stock{{What: milk, Left: 0}}},
	},
	{
		Name: "slices of something that is not in the fridge",
		Talk: []Turn{say("Kim had two slices of pizza for lunch, and Alex one.")},
		Want: Want{Diary: []Ate{{kim, lunch, "pizza", between(350, 900)}, {alex, lunch, "pizza", between(175, 450)}}},
	},
	{
		Name: "a part of something heavy that is not in the fridge",
		Talk: []Turn{say("We had a whole roast chicken from the market for dinner. Alex ate 60 percent of it and Kim 40.")},
		Want: Want{Diary: []Ate{{alex, dinner, "chicken|hähnchen", between(600, 1700)}, {kim, dinner, "chicken|hähnchen", between(400, 1150)}}},
	},
	{
		Name: "half of what is left of two things, for two people",
		Talk: []Turn{
			say("There are two cakes in the fridge. Add half of what we have of each cake as a snack, and split it evenly between Alex and Kim."),
			ifAsked("Half of both cakes, the lemon cake and the marble cake, and half of that for each of them."),
		},
		Want: Want{
			Diary: []Ate{
				{alex, snack, "zitrone|lemon", of(lemon, 87.5)},
				{kim, snack, "zitrone|lemon", of(lemon, 87.5)},
				{alex, snack, "marmor|marble", of(marble, 75)},
				{kim, snack, "marmor|marble", of(marble, 75)},
			},
			Fridge: []Stock{{What: lemon, Left: 175}, {What: marble, Left: 150}},
		},
	},
	{
		Name: "a meal that nobody had goes back into the fridge once",
		Before: func(k *Kitchen) {
			k.eat(today, alex, lunch, "Falafel Bällchen", 100)
			k.eat(today, kim, lunch, "Falafel Bällchen", 50)
		},
		Talk: []Turn{say("Remove the falafel from the lunch of both of us today, and bring it back to the fridge.")},
		Want: Want{Diary: []Ate{}, Fridge: []Stock{{What: "Falafel Bällchen", Left: 250}}},
	},
	{
		Name:   "the calories of a meal are too high",
		Before: func(k *Kitchen) { k.eat(today, alex, lunch, gouda, 100); k.eat(today, kim, lunch, gouda, 50) },
		Talk:   []Turn{say("The calories of the gouda for lunch seem too high. Reduce them by 30 percent for both of us.")},
		Want:   Want{Diary: []Ate{{alex, lunch, "gouda", about(245)}, {kim, lunch, "gouda", about(122.5)}}, Free: []string{inFridge}},
	},
	{
		Name: "something from the fridge takes the place of an ingredient",
		Talk: []Turn{say("In the lentil curry, we take the carrots from the fridge instead of the spinach.")},
		Want: Want{Recipes: []Dish{{Was: curry, Title: curry, With: map[string]string{"carrot|karotte": "200 g", "spinach|spinat": gone}}}},
	},
	{
		Name: "bought something new that is similar to what is there",
		Talk: []Turn{say("I have bought a baguette and some goat cheese.")},
		Want: Want{New: []string{"baguette", "goat|ziege"}},
	},
	{
		Name: "three stopwatches that have to ring, without names",
		Talk: []Turn{say("Create three stopwatches for 20, 25 and 30 minutes.")},
		Want: Want{Timers: []Clock{{"", 20}, {"", 25}, {"", 30}}},
	},
	{
		Name:   "remove all stopwatches",
		Before: func(k *Kitchen) { k.stopwatch("Dough"); k.stopwatch("Sausages") },
		Talk:   []Turn{say("Remove all the stopwatches.")},
		Want:   Want{Timers: []Clock{}},
	},
	{
		Name:   "rename a countdown",
		Before: func(k *Kitchen) { k.timer("Timer 1", 20); k.timer("Timer 2", 30) },
		Talk:   []Turn{say("Call the timer with 20 minutes potatoes.")},
		Want:   Want{Timers: []Clock{{"potato|kartoffel", 20}, {"timer 2", 30}}},
	},

	// --- The chat. A model that only sorted the messages once made a recipe of what somebody had eaten ---
	{
		Name: "chat: food of yesterday in percent, with more in one message",
		Talk: []Turn{write("Add 40% of the brisket with BBQ sauce to me and 20% to Kim, the raw meat was 1250 grams. It was for dinner yesterday, and we both had 250 g of roasted potatoes and one jam doughnut with it.")},
		Want: Want{Past: map[string][]Ate{yesterday: {
			{alex, dinner, "brisket", between(800, 1700)},
			{kim, dinner, "brisket", between(400, 850)},
			{alex, dinner, "potato|kartoffel", between(200, 480)},
			{kim, dinner, "potato|kartoffel", between(200, 480)},
			{alex, dinner, "doughnut|donut|krapfen|berliner", between(180, 400)},
			{kim, dinner, "doughnut|donut|krapfen|berliner", between(180, 400)},
		}}},
	},
	{
		Name: "chat: a wish for a new dish",
		Talk: []Turn{write("I want to cook something with mushrooms and cream this week")},
		Want: Want{Free: []string{inRecipes, inList}, Says: []string{"kitchen screen"}},
	},
	{
		Name: "chat: a chore and ten minutes",
		Talk: []Turn{write("Remind me to take out the compost"), write("10 minutes for the rice please")},
		Want: Want{Tasks: []string{"basil", "oven", "compost"}, Timers: []Clock{{"rice|reis", 10}}},
	},
	{
		Name: "chat: bought everything except one thing",
		Talk: []Turn{write("Bought everything except the broccoli")},
		Want: Want{List: []string{"broccoli"}, Fridge: []Stock{{What: "Butter", Left: 310}}},
	},
	{
		Name: "chat: photos of food that nobody explains",
		Talk: []Turn{{Write: true, Photos: []string{"biscuits"}, Asks: true}, write("We ate all of them as a snack, half and half")},
		Want: Want{Diary: []Ate{{alex, snack, "biscuit", about(470)}, {kim, snack, "biscuit", about(470)}}, Free: []string{inFridge}},
	},
	{
		Name: "chat: photos of what was bought",
		Talk: []Turn{write("I bought two packs of these", "biscuits")},
		Want: Want{Free: []string{inFridge}, Says: []string{"biscuit", "400 g", "470 kcal"}},
	},
	{
		Name: "chat: a message for the other person",
		Talk: []Turn{write("Send Kim a message that dinner is ready")},
		Want: Want{Messages: []string{"dinner is ready"}},
	},
}
