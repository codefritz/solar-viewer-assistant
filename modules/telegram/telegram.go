package telegram

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"solar-viewer.de/modules/domain"
)

type telegramMessage struct {
	ChatID string `json:"chat_id"`
	Text   string `json:"text"`
	ParseMode string `json:"parse_mode,omitempty"`
}

func SendWeatherOutlook(weather domain.Weather, predictedEnergy float64) {
	botToken := os.Getenv("TELEGRAM_BOT_TOKEN")
	chatID := os.Getenv("TELEGRAM_CHAT_ID")

	if botToken == "" || chatID == "" {
		log.Println("Telegram bot token or chat ID not set. Skipping Telegram notification.")
		return
	}

	text := fmt.Sprintf("☀️ *Solar Viewer Weather Outlook*\n📅 Date: %s\n☁️ Cloudiness: %d%% (morning %d%%, afternoon %d%%)\n🔆 UV index (avg): %.1f\n🌧️ Poor-weather hours: %d%%\n⏱️ Day Length: %d mins\n⚡ *Predicted Energy:* %.2f kWh",
		weather.ReportDate.Format("2006-01-02"),
		weather.Cloudiness,
		weather.CloudinessMorning,
		weather.CloudinessAfternoon,
		weather.UVIAvg,
		weather.PoorWeatherPct,
		weather.DayTimeMinutes,
		predictedEnergy,
	)

	msg := telegramMessage{
		ChatID:    chatID,
		Text:      text,
		ParseMode: "Markdown",
	}

	body, err := json.Marshal(msg)
	if err != nil {
		log.Printf("Error marshalling telegram message: %s", err)
		return
	}

	url := fmt.Sprintf("https://api.telegram.org/bot%s/sendMessage", botToken)
	resp, err := http.Post(url, "application/json", bytes.NewBuffer(body))
	if err != nil {
		log.Printf("Error sending telegram message: %s", err)
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		log.Printf("Telegram API returned non-OK status: %s", resp.Status)
		return
	}

	log.Println("Telegram weather outlook notification sent successfully.")
}
