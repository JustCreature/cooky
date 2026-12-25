// Package weather is a client for the free Open-Meteo API.
package weather

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"

	"github.com/JustCreature/cooky/internal/domain"
)

// Client reads the weather for one location.
type Client struct {
	HTTP                *http.Client
	BaseURL             string
	Latitude, Longitude string
}

// Current returns the weather right now.
func (c *Client) Current(ctx context.Context) (domain.Weather, error) {
	q := url.Values{
		"latitude": {c.Latitude}, "longitude": {c.Longitude}, "current": {"temperature_2m,weather_code"},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+"/v1/forecast?"+q.Encode(), nil)
	if err != nil {
		return domain.Weather{}, err
	}
	res, err := c.HTTP.Do(req)
	if err != nil {
		return domain.Weather{}, fmt.Errorf("open-meteo: %w", err)
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		return domain.Weather{}, fmt.Errorf("open-meteo: %s", res.Status)
	}
	var body struct {
		Current struct {
			Temperature float64 `json:"temperature_2m"`
			Code        int     `json:"weather_code"`
		} `json:"current"`
	}
	if err := json.NewDecoder(res.Body).Decode(&body); err != nil {
		return domain.Weather{}, fmt.Errorf("open-meteo: %w", err)
	}
	return domain.Weather{TemperatureC: body.Current.Temperature, Condition: condition(body.Current.Code)}, nil
}

// condition names the WMO weather codes used by Open-Meteo.
func condition(code int) string {
	switch {
	case code == 0:
		return "Clear"
	case code <= 2:
		return "Partly cloudy"
	case code == 3:
		return "Cloudy"
	case code <= 48:
		return "Fog"
	case code <= 57:
		return "Drizzle"
	case code <= 67, code >= 80 && code <= 82:
		return "Rain"
	case code <= 77, code == 85, code == 86:
		return "Snow"
	default:
		return "Thunderstorm"
	}
}
