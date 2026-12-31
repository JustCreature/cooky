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
}

// Eat says who has eaten how much of something.
type Eat struct {
	Food      string        `json:"food" minLength:"1" maxLength:"120" doc:"One product or recipe, with its name from the list. When several fit, only the word that they have used, and the app asks. When none fits, a short name such as Döner"`
	Meal      string        `json:"meal" enum:"breakfast,lunch,dinner,snack" doc:"When they have not said it, the one that fits the time and what was said before"`
	Date      string        `json:"date,omitempty" format:"date" doc:"Only when it was not today"`
	Person1   string        `json:"person1,omitempty" maxLength:"60" example:"100 g" doc:"What person1 had of it, in their words: 100 g, 2 pcs, 1 pack, or a part of the whole dish or package, such as 50% or all. ? when nobody has said how much. Never guess grams for pieces, the app knows them or asks. 0 when they had none"`
	Person2   string        `json:"person2,omitempty" maxLength:"60" example:"50%" doc:"The same for person2"`
	Shared    string        `json:"shared,omitempty" maxLength:"60" example:"330 g" doc:"With % of a product: how much of it they have shared, when that was not the whole package"`
	Again     bool          `json:"again,omitempty" doc:"true: a second portion, on top of what the diary has, such as another 100 g or one more. false: they report the same meal once more or correct it, and the amount in the diary changes to this one"`
	Elsewhere bool          `json:"elsewhere,omitempty" doc:"It is not from this kitchen, but from a restaurant or a shop"`
	Piece     string        `json:"piece,omitempty" maxLength:"60" example:"20 g" doc:"What one piece weighs, when they have said that"`
	Values    *FoodValues   `json:"values,omitempty" doc:"Needed for food that is not in the list, as you estimate it. Leave it out for all other food, unless a nutrition table is on a photo"`
	Package   *EatenPackage `json:"package,omitempty" doc:"Only for food with a photo of its package"`
}

// FoodValues are the values of food that the fridge does not know.
type FoodValues struct {
	Of string `json:"of" maxLength:"60" example:"1 pcs" doc:"The amount that has these values: 1 pcs for a whole one, as it is usually served and with everything that belongs to it, or 100 g"`
	GivenMacros
	Source     string `json:"source,omitempty" enum:"estimate,label,manual" default:"estimate" doc:"label: from a nutrition table. manual: the person has said them"`
	Confidence *int   `json:"confidence,omitempty" minimum:"0" maximum:"100" doc:"How sure you are"`
}

const usualConfidence = 60 // of an estimate, when nobody says how sure it is

// Settled fills in what is missing about the values.
func (v FoodValues) Settled() FoodValues {
	v.Source = cmp.Or(v.Source, SourceEstimate)
	if v.Confidence == nil {
		v.Confidence = new(usualConfidence)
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
	Holds    string   `json:"holds,omitempty" maxLength:"60" example:"4 pcs, 400 g" doc:"What the packaging says about its size"`
	Category string   `json:"category,omitempty" enum:"produce,pantry,dairy,protein,bakery,frozen,other"`
	Photo    string   `json:"photo,omitempty" maxLength:"60" doc:"The number of the photo that shows its front best"`
	Photos   []string `json:"photos,omitempty" maxItems:"30" doc:"Names of all other uploaded photos that show it"`
}

// CorrectMeal corrects what the diary says.
type CorrectMeal struct {
	Food       string   `json:"food" minLength:"1" maxLength:"120" doc:"What is wrong, with its name in the diary"`
	Meal       string   `json:"meal,omitempty" enum:"breakfast,lunch,dinner,snack" doc:"Where it is now"`
	Date       string   `json:"date,omitempty" format:"date" doc:"Where it is now, when that is not today"`
	Person1    string   `json:"person1,omitempty" maxLength:"60" example:"0" doc:"What person1 really had of it, or of the part: 50 g, 2 pcs or 30%. 0 when they had none, which removes it. Leave out who is right"`
	Person2    string   `json:"person2,omitempty" maxLength:"60" doc:"The same for person2"`
	Part       string   `json:"part,omitempty" maxLength:"120" doc:"The ingredient of this dish that was different"`
	PartAmount string   `json:"part_amount,omitempty" maxLength:"60" example:"200 g" doc:"With part: how much of it was in the whole dish, for both. 0 when there was none in it"`
	ToPerson   string   `json:"to_person,omitempty" enum:"person1,person2" doc:"Who has really eaten it"`
	ToMeal     string   `json:"to_meal,omitempty" enum:"breakfast,lunch,dinner,snack" doc:"The right meal"`
	ToDate     string   `json:"to_date,omitempty" format:"date" doc:"The right day"`
	ToFood     string   `json:"to_food,omitempty" maxLength:"120" doc:"What it really was, as in eat"`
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
	Amount string `json:"amount,omitempty" maxLength:"60" example:"2 l" doc:"Only when they have said it"`

	Category string `json:"category,omitempty" enum:"produce,pantry,dairy,protein,bakery,frozen,other"`
}

// LookUp asks for something that is not in the short description of the kitchen.
type LookUp struct {
	What string `json:"what" enum:"day,days,recipe,product" doc:"day: the diary of a day. days: the sums of every day from date to to. recipe: all steps. product: everything about one"`
	Name string `json:"name,omitempty" maxLength:"200" doc:"Of the recipe or product"`
	Date string `json:"date,omitempty" format:"date"`
	To   string `json:"to,omitempty" format:"date"`
}

// ControlTimers does something with timers.
type ControlTimers struct {
	What    string `json:"what" enum:"start,prepare,stopwatch,pause,continue,stop,left,add,warn" doc:"prepare: it waits until somebody starts it. left: how much time is left. add: minutes more, or less when they are negative. warn: tell them when only these minutes are left"`
	Name    string `json:"name,omitempty" maxLength:"60" doc:"Of the timer, such as Eggs, when they have said one"`
	Minutes int    `json:"minutes,omitempty" minimum:"-1440" maximum:"1440" doc:"With pause, continue, stop and left only to say which timer: the one with 3 minutes"`
	Seconds int    `json:"seconds,omitempty" minimum:"-3600" maximum:"3600"`
	All     bool   `json:"all,omitempty" doc:"All timers"`
}

// ChangeTask changes the kitchen tasks.
type ChangeTask struct {
	Title  string `json:"title" minLength:"1" maxLength:"200" doc:"Short, such as Water the basil"`
	Done   bool   `json:"done,omitempty" doc:"It is done"`
	Remove bool   `json:"remove,omitempty" doc:"Nobody has to do it any more"`
}

// GiveFeedback is about the app itself.
type GiveFeedback struct {
	Text string `json:"text" minLength:"1" maxLength:"5000" doc:"All of it, in their words"`
}
