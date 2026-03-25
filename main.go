package main

import (
	"database/sql"
	"fmt"
	"log"
	"net/url"
	"strings"
	"time"

	"github.com/gocolly/colly/v2"
	_ "github.com/lib/pq"
)

type Article struct {
	Title     string
	Link      string
	FullText  string
	Date      string
	CharCount int
}

func main() {
	searchQuery := []string{
		"golang разработчик",
		"golang первые шаги",
		"сложно ли учить golang",
		"go разработчик опыт",
		"golang джуниор",
	}
	var articles []Article
	seenLinks := make(map[string]bool)

	c := colly.NewCollector(
		colly.AllowedDomains("habr.com", "www.habr.com"),
		colly.Async(false),
	)

	detailCollector := c.Clone()

	c.Limit(&colly.LimitRule{
		DomainGlob:  "*habr.com",
		Delay:       2 * time.Second,
		RandomDelay: 1 * time.Second,
	})

	detailCollector.Limit(&colly.LimitRule{
		DomainGlob:  "*habr.com",
		Delay:       2 * time.Second,
		RandomDelay: 1 * time.Second,
	})

	var articlesFoundOnPage int

	cutoffDate := time.Date(2023, 1, 1, 0, 0, 0, 0, time.UTC)

	c.OnHTML("article.tm-articles-list__item", func(e *colly.HTMLElement) {

		// Очищаем заголовок от лишних пробелов
		title := strings.TrimSpace(e.ChildText("h2.tm-title"))
		link := e.ChildAttr("h2.tm-title a.tm-title__link", "href")

		// ИСПРАВЛЕНИЕ 1: Берем машиночитаемую дату из атрибута datetime
		dateStr := e.ChildAttr("time", "datetime")

		if title != "" && link != "" {

			articleDate, err := time.Parse(time.RFC3339, dateStr)

			// Если произошла ошибка при чтении даты, выводим её, чтобы не гадать
			if err != nil {
				log.Printf("Не смогли прочитать дату для '%s': %v\n", title, err)
			} else if articleDate.Before(cutoffDate) {
				// ИСПРАВЛЕНИЕ 2: Используем Printf и \n
				fmt.Printf("[-] Пропуск старой: %s\n", title)
				return
			}

			fullLink := "https://habr.com" + link

			if !seenLinks[fullLink] {
				seenLinks[fullLink] = true

				ctx := colly.NewContext()
				ctx.Put("title", title)
				// ИСПРАВЛЕНИЕ 3: Передаем fullLink вместо link
				ctx.Put("link", fullLink)
				ctx.Put("date", dateStr)

				detailCollector.Request("GET", fullLink, nil, ctx, nil)
			}
			articlesFoundOnPage++
		}
	})
	detailCollector.OnHTML("div.article-formatted-body", func(e *colly.HTMLElement) {
		title := e.Request.Ctx.Get("title")
		link := e.Request.Ctx.Get("link")
		date := e.Request.Ctx.Get("date")

		fullText := strings.TrimSpace(e.Text)
		charCount := len([]rune(fullText))

		articles = append(articles, Article{
			Title:     title,
			Link:      link,
			FullText:  fullText,
			Date:      date,
			CharCount: charCount,
		})

		fmt.Printf("Download: %s (summa: %d)\n", title, charCount)

	})

	c.OnRequest(func(r *colly.Request) {
		fmt.Println("Парсинг страниц:", r.URL.String())
	})

	maxPages := 5

	for _, query := range searchQuery {
		fmt.Printf("\n>>> Начинаем поиск по фразе: '%s'\n", query)
		encodedQuery := url.QueryEscape(query)

		for page := 1; page <= maxPages; page++ {
			articlesFoundOnPage = 0

			var targetURL string
			if page == 1 {
				targetURL = fmt.Sprintf("https://habr.com/ru/search/?q=%s&target_type=posts&order=relevance", encodedQuery)
			} else {
				targetURL = fmt.Sprintf("https://habr.com/ru/search/page%d/?q=%s&target_type=posts&order=relevance", page, encodedQuery)
			}

			err := c.Visit(targetURL)
			if err != nil {
				log.Printf("Ошибка при поиске '%s': %v\n", query, err)
			}

			if articlesFoundOnPage == 0 {
				fmt.Println("Больше статей по этому запросу нет, переходим к следующей фразе")
				break
			}
		}
	}

	saveToDB(articles)
}

func saveToDB(articles []Article) {
	connStr := "host=localhost dbname=habr_parser sslmode=disable"
	db, err := sql.Open("postgres", connStr)
	if err != nil {
		log.Fatalf("Error connecting to database: %v", err)
	}
	defer db.Close()

	err = db.Ping()
	if err != nil {
		log.Fatalf("Error pinging database: %v", err)
	}

	fmt.Println("\nSaving data in PostgreSQL...")
	savedCount := 0

	for _, article := range articles {
		query := `
		INSERT INTO articles (title, link, full_text, date, char_count)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (link) DO NOTHING
		`

		result, err := db.Exec(query, article.Title, article.Link, article.FullText, article.Date, article.CharCount)
		if err != nil {
			log.Printf("Error inserting article '%s': %v\n", article.Title, err)
			continue
		}
		rowsAffected, _ := result.RowsAffected()
		if rowsAffected > 0 {
			savedCount++
		}
	}

	fmt.Printf("Успешно добавлено %d новых уникальных статей в базу данных.\n", savedCount)
}
