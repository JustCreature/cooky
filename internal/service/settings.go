package service

import (
	"context"
	"fmt"
	"strings"

	"github.com/JustCreature/cooky/internal/domain"
	"github.com/JustCreature/cooky/internal/events"
	"github.com/JustCreature/cooky/internal/repo"
)

// TopicSettings is published when the household changes a setting.
const TopicSettings = "settings"

// Settings knows the language of the household and the country where it shops.
type Settings struct {
	repo    *repo.Settings
	hub     *events.Hub
	country string
}

// NewSettings returns a Settings service. The country is its English name, such as "Germany".
func NewSettings(r *repo.Settings, hub *events.Hub, country string) *Settings {
	return &Settings{repo: r, hub: hub, country: country}
}

// Get returns the settings.
func (s *Settings) Get(ctx context.Context) (domain.Settings, error) { return s.repo.Get(ctx) }

// Set replaces the settings. Recipes and goods that exist keep their language.
func (s *Settings) Set(ctx context.Context, settings domain.Settings) error {
	settings.Assistant = strings.TrimSpace(settings.Assistant)
	if settings.Assistant != "" && len([]rune(plainWords(settings.Assistant))) < 2 {
		return fmt.Errorf("%w: a name needs at least two letters, or the assistant hears it everywhere", domain.ErrInvalid)
	}
	if err := s.repo.Set(ctx, settings); err != nil {
		return err
	}
	s.hub.Publish(TopicSettings)
	return nil
}

// language returns the English name of the language of the kitchen.
func (s *Settings) language(ctx context.Context) (string, error) {
	settings, err := s.repo.Get(ctx)
	return settings.LanguageName(), err
}

// answerRule tells Gemini in which language it answers. People mix languages in a sentence, and goods have the names of their packages, so
// an assistant that follows the speaker changes its language all the time.
func (s *Settings) answerRule(ctx context.Context) (string, error) {
	language, err := s.language(ctx)
	return fmt.Sprintf("Always answer in %s, whatever language people use, also when they mix several, and when a product has a name in another one.", language), err
}

// called tells Gemini its name.
func (s *Settings) called(ctx context.Context) (name, rule string, err error) {
	settings, err := s.repo.Get(ctx)
	return settings.Assistant, fmt.Sprintf("People call you %s.", settings.Assistant), err
}

// household introduces the people to Gemini.
func (s *Settings) household() string {
	return fmt.Sprintf("You help a household of two people who cook at home in %[1]s. "+
		"Use metric units and degrees Celsius, and ingredients that ordinary supermarkets in %[1]s sell.", s.country)
}

// goodsRules tells Gemini how to name food that is not on a package.
func (s *Settings) goodsRules(ctx context.Context) (string, error) {
	language, err := s.language(ctx)
	return fmt.Sprintf(`- Names of goods are short and always in %[1]s, whatever language the person, the video or an earlier name uses.
- When a package in %[2]s has a name that a reader of %[1]s would not expect, add it in brackets, for example "Curd cheese (Magerquark)".
- Recipes and ideas use only goods that supermarkets in %[2]s sell: replace what is hard to get there with the closest product that is not.
  Never replace what somebody has eaten, has at home, or asks to buy.`,
		language, s.country), err
}
