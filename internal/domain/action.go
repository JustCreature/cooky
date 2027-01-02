package domain

import "cmp"

// The actions are what the assistant can do with one call. Their fields are what somebody has said: the names of things and amounts in words. Everything
// else is up to the app, so the descriptions here are all that a model has to know about them.

// ActionPath is where the endpoints of the actions are, followed by their names.
const ActionPath = "/api/actions/"

// Outcome is what has become of an action.
type Outcome struct {
	Done     bool      `json:"done" doc:"It was done, or it was already so. Otherwise nothing has changed"`
	Text     string    `json:"text" doc:"What to say to the person. In the language of the kitchen when that is English or German, and otherwise in English"`
	Confirm  string    `json:"confirm,omitempty" doc:"Something would be lost. When the person has said yes, call it again with confirmed"`
	Facts    string    `json:"facts,omitempty" doc:"What somebody wanted to look up"`
	Receipts []Receipt `json:"receipts,omitempty" doc:"What has changed in the diary and in the fridge"`

	Bought  []string          `json:"bought,omitempty" doc:"What was bought"`
	Counted map[int64]float64 `json:"counted,omitempty" doc:"How much of each product was bought and is in the fridge now, by its id. Photos of the same purchase do not count again"`
}

// Eat says who has eaten how much of something.
type Eat struct {
	Food      string        `json:"food" minLength:"1" maxLength:"120" doc:"One product or recipe, with its name from the list. When several fit, only the word that they have used, and the app asks. When none fits, a short name such as Döner"`
	Meal      string        `json:"meal" enum:"breakfast,lunch,dinner,snack" doc:"When they have not said it, the one that fits the time and what was said before"`
	Date      string        `json:"date,omitempty" format:"date" doc:"Only when it was not today"`
	Person1   string        `json:"person1,omitempty" maxLength:"60" example:"100 g" doc:"What person1 had of it, in their words: 100 g, 2 slices, 4 sticks, 1 plate, 1 pack, 2 pcs when they have only said a number, or a part of the whole dish or package, such as 50% or all. ? when nobody has said how much, and same when it was as much as the last time. Never guess grams for pieces, the app knows them or asks. 0 when they had none, and empty when it is not about them"`
	Person2   string        `json:"person2,omitempty" maxLength:"60" example:"50%" doc:"The same for person2"`
	Shared    string        `json:"shared,omitempty" maxLength:"60" example:"330 g" doc:"With %: how much all of it was, such as 1200 g of a roast, estimated when nobody has said it. Of a product only when that was not the whole package: 330 g, or 50% when they say that they had half of what is there. Leave it out when they had all of it"`
	Again     bool          `json:"again,omitempty" doc:"true: a second portion, on top of what the diary has, such as another 100 g or one more. false: they report the same meal once more or correct it, and the amount in the diary changes to this one"`
	Elsewhere bool          `json:"elsewhere,omitempty" doc:"It is not from this kitchen, but from a restaurant or a snack bar"`
	Piece     string        `json:"piece,omitempty" maxLength:"60" example:"20 g" doc:"What one piece weighs, when they have said that"`
	Values    *FoodValues   `json:"values,omitempty" doc:"Of food that is in none of the lists, as you estimate it from what they say and from photos. Leave it out for all other food, unless a nutrition table is on a photo"`
	Package   *EatenPackage `json:"package,omitempty" doc:"Only for food with a photo of its package"`
}

// Both is for something that both of People have had.
const Both = "both"

// CopyEaten says that people have had something again that is in the diary already.
type CopyEaten struct {
	Foods    []string `json:"foods,omitempty" maxItems:"20" doc:"What they had again, each with a short name, such as chicken patty. Only these are copied, and nothing else of that meal. It can also have been an ingredient of a dish"`
	Whole    bool     `json:"whole,omitempty" doc:"true only when they want everything of that meal: copy that breakfast, the same dinner as yesterday. Foods then only say which meal it was"`
	Meal     string   `json:"meal" enum:"breakfast,lunch,dinner,snack" doc:"Which meal it is now. When they have not said it, the one that fits the time"`
	Date     string   `json:"date,omitempty" format:"date" doc:"The day of it now, only when that is not today"`
	For      string   `json:"for,omitempty" enum:"person1,person2,both" doc:"Who has had it now. Leave it out when they name nobody: then whoever had it at that time"`
	ThenMeal string   `json:"then_meal,omitempty" enum:"breakfast,lunch,dinner,snack" doc:"Which meal it was at that time, only when they say it"`
	ThenDate string   `json:"then_date,omitempty" format:"date" doc:"The day at that time, only when they say it. Of several days, such as last week, the first one. The app takes the nearest day with this food"`
	ThenTo   string   `json:"then_to,omitempty" format:"date" doc:"And the last one"`
}

// FoodValues are the values of food that the fridge does not know.
type FoodValues struct {
	Of string `json:"of" maxLength:"60" example:"1 pcs" doc:"The amount that has these values: 1 pcs for a whole one, as it is usually served and with everything that belongs to it, or 100 g. Raw when they have said a raw weight"`
	GivenMacros
	Source     string `json:"source,omitempty" enum:"estimate,label,manual" default:"estimate" doc:"label: from a nutrition table. manual: the person has said them"`
	Confidence *int   `json:"confidence,omitempty" minimum:"0" maximum:"100" doc:"How sure you are"`
	Seen       bool   `json:"seen,omitempty" doc:"The food is on a photo. Otherwise, what the diary has from the last time goes before an estimate"`
}

const usualConfidence = 60 // of an estimate, when nobody says how sure it is

// Settled fills in what is missing about the values.
func (v FoodValues) Settled() FoodValues {
	v.Source = cmp.Or(v.Source, SourceEstimate)
	if v.Confidence == nil {
		v.Confidence = new(usualConfidence)
	}
	if v.Source == SourceEstimate {
		v.GivenMacros = v.agree()
	}
	return v
}

// Per100 returns the values of 100 g, or false when nobody knows how many grams they are of.
func (v *FoodValues) Per100() (FoodValues, bool) {
	if v == nil {
		return FoodValues{}, false
	}
	of, ok := ParseHad(v.Of)
	grams, weighed := ProductDraft{}.Grams(of.Amount, of.Unit)
	if !ok || !weighed || grams == 0 {
		return FoodValues{}, false
	}
	per100 := v.Settled()
	per100.Of, per100.GivenMacros = "100 g", v.Times(100/grams)
	return per100, true
}

// EatenPackage is the package that some food came from.
type EatenPackage struct {
	Barcode  string   `json:"barcode,omitempty" pattern:"^[0-9]{8,14}$" doc:"Only from files"`
	Holds    string   `json:"holds,omitempty" maxLength:"60" example:"4 pcs, 400 g" doc:"What the packaging says about its size, and empty when no photo shows that"`
	Category string   `json:"category,omitempty" enum:"produce,pantry,dairy,protein,bakery,frozen,other"`
	Photo    string   `json:"photo,omitempty" maxLength:"60" doc:"The number of the photo that shows its front best"`
	Photos   []string `json:"photos,omitempty" maxItems:"30" doc:"Names of all other uploaded photos that show it"`
}

// CorrectMeal corrects what the diary says.
type CorrectMeal struct {
	Food       string   `json:"food" minLength:"1" maxLength:"120" doc:"What is wrong, with its name in the diary"`
	Meal       string   `json:"meal,omitempty" enum:"breakfast,lunch,dinner,snack" doc:"Where it is now"`
	Date       string   `json:"date,omitempty" format:"date" doc:"Where it is now, when that is not today"`
	Person1    string   `json:"person1,omitempty" maxLength:"60" example:"0" doc:"What person1 really had of it, or of the part when there is one: 50 g, 2 pcs or 30%. 0 when they had none, which removes it. = when the diary is right about them"`
	Person2    string   `json:"person2,omitempty" maxLength:"60" doc:"The same for person2"`
	Part       string   `json:"part,omitempty" maxLength:"120" doc:"Only when one ingredient of a dish was different, such as the fries: its name. Otherwise an empty text, also when somebody had more or less of the dish"`
	PartAmount string   `json:"part_amount,omitempty" maxLength:"60" example:"200 g" doc:"With part: how much of it was in the whole dish, for both. 0 when there was none in it"`
	ToPerson   string   `json:"to_person,omitempty" enum:"person1,person2" doc:"Only when it was somebody else: who has really eaten it"`
	ToMeal     string   `json:"to_meal,omitempty" enum:"breakfast,lunch,dinner,snack" doc:"The right meal"`
	ToDate     string   `json:"to_date,omitempty" format:"date" doc:"The right day"`
	ToFood     string   `json:"to_food,omitempty" maxLength:"120" doc:"What it really was, as in eat"`
	KcalBy     string   `json:"kcal_by,omitempty" maxLength:"60" example:"-30%" doc:"When only the calories are too high or too low: by how much. The amounts stay, so person1 and person2 are ="`
	Kcal       *float64 `json:"kcal,omitempty" minimum:"0" maximum:"20000" doc:"What this portion had, when the person knows that better"`
	Protein    *float64 `json:"protein,omitempty" minimum:"0" maximum:"2000"`
	Fat        *float64 `json:"fat,omitempty" minimum:"0" maximum:"2000"`
	Carbs      *float64 `json:"carbs,omitempty" minimum:"0" maximum:"2000"`
}

// ChangeStock says what is different about a product of the fridge.
type ChangeStock struct {
	Product   string   `json:"product" minLength:"1" maxLength:"120" doc:"With its name from the list, or a short name for a new one"`
	Left      string   `json:"left,omitempty" maxLength:"60" example:"200 g" doc:"How much there is now: 200 g, 3 pcs, 2 pack, or only have, low or out"`
	Add       string   `json:"add,omitempty" maxLength:"60" example:"1 pack" doc:"How much there is more than before"`
	Piece     string   `json:"piece,omitempty" maxLength:"60" example:"20 g" doc:"What one piece weighs"`
	Package   string   `json:"package,omitempty" maxLength:"60" example:"4 pcs, 400 g" doc:"What one package holds"`
	Name      string   `json:"name,omitempty" maxLength:"120" doc:"Its new name"`
	Category  string   `json:"category,omitempty" enum:"produce,pantry,dairy,protein,bakery,frozen,other"`
	Kcal      *float64 `json:"kcal,omitempty" minimum:"0" maximum:"950" doc:"This and the next ones are for 100 g, only those that are different"`
	Protein   *float64 `json:"protein,omitempty" minimum:"0" maximum:"100"`
	Fat       *float64 `json:"fat,omitempty" minimum:"0" maximum:"100"`
	Carbs     *float64 `json:"carbs,omitempty" minimum:"0" maximum:"100"`
	Fiber     *float64 `json:"fiber,omitempty" minimum:"0" maximum:"100"`
	Estimated bool     `json:"estimated,omitempty" doc:"You have estimated these values, because they have asked you to"`
	Delete    bool     `json:"delete,omitempty" doc:"The app should forget this product. When it is only used up, left is out"`
	Confirmed string   `json:"confirmed,omitempty" maxLength:"200" doc:"What confirm said, after the person has said yes"`
}

// ChangeShopping changes the shopping list.
type ChangeShopping struct {
	Need   []Wanted `json:"need,omitempty" maxItems:"100" doc:"What they want to buy"`
	Bought []Wanted `json:"bought,omitempty" maxItems:"100" doc:"What they have bought. It is in the fridge then"`
	Out    []string `json:"out,omitempty" maxItems:"100" doc:"What has run out. It goes on the list"`
	Remove []string `json:"remove,omitempty" maxItems:"100" doc:"What they do not need any more"`
	Clear  bool     `json:"clear,omitempty" doc:"Take away everything that is checked off"`
}

// Wanted is something to buy.
type Wanted struct {
	Name   string `json:"name" minLength:"1" maxLength:"120" doc:"As on the list or in the fridge, when it is there"`
	Amount string `json:"amount" maxLength:"60" example:"2 l" doc:"Empty when they have not said it"`

	Category string `json:"category,omitempty" enum:"produce,pantry,dairy,protein,bakery,frozen,other"`
}

// SaveRecipe writes down a new recipe.
type SaveRecipe struct {
	Title       string       `json:"title" minLength:"1" maxLength:"200"`
	Ingredients []RecipeItem `json:"ingredients,omitempty" maxItems:"100" doc:"When they have said what is in it. For an idea, such as something with mushrooms, use invent instead"`
	Steps       []RecipeStep `json:"steps,omitempty" maxItems:"50" doc:"What they have said, or how it is usually cooked, in a few steps"`
	Servings    int          `json:"servings,omitempty" minimum:"1" maximum:"50" doc:"2 when they have not said it"`
	Minutes     int          `json:"minutes,omitempty" minimum:"0" maximum:"6000" doc:"How long all of it takes"`
	Invent      string       `json:"invent,omitempty" maxLength:"2000" doc:"Instead of ingredients and steps: what they feel like, in their words, when the app should think of a recipe itself. That takes a minute"`
	Plan        bool         `json:"plan,omitempty" doc:"They want to cook it soon, or to buy what is missing for it"`
}

// RecipeItem is an ingredient in the words of a person.
type RecipeItem struct {
	Name      string `json:"name" minLength:"1" maxLength:"120" doc:"As in the fridge, when it is there"`
	Amount    string `json:"amount" maxLength:"60" example:"300 g" doc:"In g, ml, pcs, tbsp, tsp or pack, and empty when nobody has said it. For a change, it is all of it then, or the difference with a sign: +50 g, -1 pcs"`
	Category  string `json:"category,omitempty" enum:"produce,pantry,dairy,protein,bakery,frozen,other"`
	InsteadOf string `json:"instead_of,omitempty" maxLength:"120" doc:"Only when it takes the place of another ingredient of the recipe: the name of that one. Without an amount, there is as much of it as there was of the other"`
}

// RecipeStep is a step of a recipe that is new or changes.
type RecipeStep struct {
	Step    int     `json:"step,omitempty" minimum:"1" maximum:"50" doc:"Only to change a step of a recipe: its number. Without it, this is a new one at the end"`
	Title   string  `json:"title,omitempty" maxLength:"120" doc:"Two or three words"`
	Text    string  `json:"text,omitempty" maxLength:"2000"`
	Minutes float64 `json:"minutes,omitempty" minimum:"0" maximum:"1440" doc:"Of its timer, when it needs one"`
	Remove  bool    `json:"remove,omitempty"`
}

// ChangeRecipe changes a recipe, what people want to do with it, or takes changes back.
type ChangeRecipe struct {
	Recipe      string       `json:"recipe" minLength:"1" maxLength:"200" doc:"Its title from the list"`
	Title       string       `json:"title,omitempty" maxLength:"200" doc:"Its new title"`
	Ingredients []RecipeItem `json:"ingredients,omitempty" maxItems:"100" doc:"Only what is new or has another amount now"`
	Remove      []string     `json:"remove,omitempty" maxItems:"100" doc:"Ingredients that are not in it any more"`
	Steps       []RecipeStep `json:"steps,omitempty" maxItems:"50" doc:"Only those that are new or different. look_up shows all of them"`
	Servings    int          `json:"servings,omitempty" minimum:"1" maximum:"50"`
	Minutes     int          `json:"minutes,omitempty" minimum:"0" maximum:"6000" doc:"How long all of it takes"`
	Plan        *bool        `json:"plan,omitempty" doc:"true: they want to cook it, also on another day, or need its ingredients, and what is missing goes on the shopping list. false: not any more"`
	Favorite    *bool        `json:"favorite,omitempty"`
	Undo        bool         `json:"undo,omitempty" doc:"Take its last change back"`
	Redo        bool         `json:"redo,omitempty" doc:"Bring back what was undone"`
	Delete      bool         `json:"delete,omitempty"`
	Confirmed   string       `json:"confirmed,omitempty" maxLength:"200" doc:"What confirm said, after the person has said yes"`
}

// Cook is about the recipe on the stove.
type Cook struct {
	What      string `json:"what" enum:"start,next,repeat,used,finish,abandon" doc:"start: they begin to cook a recipe now. next: a step is done. repeat: read the step again. used: only this dish is different from its recipe. finish: it is cooked. abandon: they stop, and nobody eats it"`
	Recipe    string `json:"recipe,omitempty" maxLength:"200" doc:"With start: its title from the list"`
	Food      string `json:"food,omitempty" maxLength:"120" doc:"With used: the ingredient. Otherwise empty"`
	Amount    string `json:"amount,omitempty" maxLength:"60" example:"200 g" doc:"With used: all of it that is in the dish, or the difference with a sign. 0 when it is not in there. Otherwise empty"`
	Meal      string `json:"meal,omitempty" enum:"breakfast,lunch,dinner,snack" doc:"With finish: when they eat it. Needed with person1 and person2"`
	Date      string `json:"date,omitempty" format:"date" doc:"Only when they do not eat it today"`
	Person1   string `json:"person1,omitempty" maxLength:"60" example:"50%" doc:"With finish: what part of all of it person1 has eaten, when they have said it"`
	Person2   string `json:"person2,omitempty" maxLength:"60" example:"50%" doc:"The same for person2"`
	SaveAs    string `json:"save_as,omitempty" maxLength:"200" doc:"With finish: also keep the dish, as it was cooked, as a new recipe with this title"`
	Confirmed string `json:"confirmed,omitempty" maxLength:"200" doc:"What confirm said, after the person has said yes"`
}

// Improvise is about dishes without a recipe.
type Improvise struct {
	What    string   `json:"what" enum:"start,note,continue,finish,eaten,split,merge,write" doc:"start: they cook without a recipe. note: what they do, add or correct, also for a paused one. finish: they are done, which only pauses it. continue: go on with a paused one. eaten: who has had how much. split: a part of it is a dish of its own. merge: put another one into it. write: they want its recipe, also once more after a correction"`
	Name    string   `json:"name,omitempty" maxLength:"200" doc:"Of the improvisation, from the list. Leave it out for the one that they cook now. With start: only when they have given it a name"`
	Text    string   `json:"text,omitempty" maxLength:"1000" doc:"With note: all of their words. The app finds the ingredients in it"`
	Meal    string   `json:"meal,omitempty" enum:"breakfast,lunch,dinner,snack" doc:"With eaten"`
	Date    string   `json:"date,omitempty" format:"date" doc:"Only when it was not today"`
	Person1 string   `json:"person1,omitempty" maxLength:"60" example:"50%" doc:"With eaten: what part of all of it person1 has had. Never assume it"`
	Person2 string   `json:"person2,omitempty" maxLength:"60" example:"50%" doc:"The same for person2"`
	Part    []string `json:"part,omitempty" maxItems:"100" doc:"With split: the ingredients that belong to the new dish"`
	Title   string   `json:"title,omitempty" maxLength:"200" doc:"With split: the name of the new dish. With write: the name of the recipe, when they have said one"`
	Rest    string   `json:"rest,omitempty" maxLength:"200" doc:"With split: a new name for what stays, when the old one has the new dish in it"`
	Other   string   `json:"other,omitempty" maxLength:"200" doc:"With merge: the one that is put into it"`
}

// LookUp asks for something that is not in the short description of the kitchen.
type LookUp struct {
	What string `json:"what" enum:"day,days,eaten,recipe,product" doc:"day: the diary of a day. days: the sums of every day from date to to. eaten: what they had from date to to, or when they had some food in the last two months, and how much of it. recipe: all steps. product: everything about one"`
	Name string `json:"name,omitempty" maxLength:"200" doc:"Of the food, recipe or product"`
	Meal string `json:"meal,omitempty" enum:"breakfast,lunch,dinner,snack" doc:"With eaten: only this one"`
	Date string `json:"date,omitempty" format:"date"`
	To   string `json:"to,omitempty" format:"date"`
}

// ControlTimers does something with timers.
type ControlTimers struct {
	What    string `json:"what" enum:"start,prepare,stopwatch,pause,continue,stop,remove,restore,left,add,warn,rename" doc:"start: it runs for these minutes. prepare: it waits until somebody starts it, and without minutes it is a stopwatch. stopwatch: it counts up, and has no minutes. stop: it ends, and a stopwatch still shows its time. remove: that disappears, too. restore: what was stopped or removed by mistake comes back. left: how much time is left. add: minutes more, or less when they are negative. warn: tell them when only these minutes are left, or when a stopwatch has counted them. rename: it gets new_name"`
	Name    string `json:"name,omitempty" maxLength:"60" doc:"Of the timer, such as Eggs, when they have said one. Several have commas between them: those two are the last two that you have talked about"`
	Minutes int    `json:"minutes,omitempty" minimum:"-1440" maximum:"1440" doc:"With pause, continue, stop and left only to say which timer: the one with 3 minutes"`
	Seconds int    `json:"seconds,omitempty" minimum:"-3600" maximum:"3600"`
	All     bool   `json:"all,omitempty" doc:"All timers"`
	NewName string `json:"new_name,omitempty" maxLength:"60" doc:"With rename"`
}

// ChangeTask changes the kitchen tasks.
type ChangeTask struct {
	Title  string `json:"title" minLength:"1" maxLength:"200" doc:"Short, such as Water the basil"`
	Done   bool   `json:"done,omitempty" doc:"It is done"`
	Remove bool   `json:"remove,omitempty" doc:"Nobody has to do it any more"`
}

// SendMessage is for the other person, who is not in the kitchen.
type SendMessage struct {
	To   string `json:"to" enum:"person1,person2" doc:"Who gets it"`
	From string `json:"from,omitempty" enum:"person1,person2" doc:"Who sends it, when that is known"`
	Text string `json:"text" minLength:"1" maxLength:"1000" doc:"In their words"`
}

// GiveFeedback is about the app itself.
type GiveFeedback struct {
	Text string `json:"text" minLength:"1" maxLength:"5000" doc:"All of it, in their words"`
}
