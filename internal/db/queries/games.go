package queries

import (
	"context"
	"errors"
	"fmt"

	"github.com/evan/football-picks/internal/models"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const gameColumns = `id, week_id, espn_game_id, home_team, away_team, home_team_name, away_team_name,
	       home_team_record, away_team_record,
	       spread, kickoff_at, home_score, away_score, winner, period, display_clock, status,
	       included_in_picks, created_at, updated_at`

type rowScanner interface {
	Scan(...any) error
}

func scanGame(row rowScanner, g *models.Game) error {
	return row.Scan(
		&g.ID, &g.WeekID, &g.ESPNGameID, &g.HomeTeam, &g.AwayTeam,
		&g.HomeTeamName, &g.AwayTeamName, &g.HomeTeamRecord, &g.AwayTeamRecord, &g.Spread, &g.KickoffAt,
		&g.HomeScore, &g.AwayScore, &g.Winner, &g.Period, &g.DisplayClock, &g.Status,
		&g.IncludedInPicks, &g.CreatedAt, &g.UpdatedAt,
	)
}

// GetGamesByWeek returns only included games for regular users.
func GetGamesByWeek(ctx context.Context, pool *pgxpool.Pool, weekID int) ([]models.Game, error) {
	rows, err := pool.Query(ctx, `
		SELECT `+gameColumns+`
		FROM games
		WHERE week_id = $1 AND included_in_picks = TRUE
		ORDER BY kickoff_at ASC
	`, weekID)
	if err != nil {
		return nil, fmt.Errorf("get games by week: %w", err)
	}
	defer rows.Close()

	var games []models.Game
	for rows.Next() {
		var g models.Game
		if err := scanGame(rows, &g); err != nil {
			return nil, fmt.Errorf("scan game: %w", err)
		}
		games = append(games, g)
	}
	return games, rows.Err()
}

// GetAllGamesByWeek returns all games regardless of included_in_picks — admin use.
func GetAllGamesByWeek(ctx context.Context, pool *pgxpool.Pool, weekID int) ([]models.Game, error) {
	rows, err := pool.Query(ctx, `
		SELECT `+gameColumns+`
		FROM games
		WHERE week_id = $1
		ORDER BY kickoff_at ASC
	`, weekID)
	if err != nil {
		return nil, fmt.Errorf("get all games by week: %w", err)
	}
	defer rows.Close()

	var games []models.Game
	for rows.Next() {
		var g models.Game
		if err := scanGame(rows, &g); err != nil {
			return nil, fmt.Errorf("scan game: %w", err)
		}
		games = append(games, g)
	}
	return games, rows.Err()
}

func GetGameByID(ctx context.Context, pool *pgxpool.Pool, id uuid.UUID) (*models.Game, error) {
	g := &models.Game{}
	err := scanGame(pool.QueryRow(ctx, `
		SELECT `+gameColumns+`
		FROM games WHERE id = $1
	`, id), g)
	if err != nil {
		return nil, fmt.Errorf("get game by id: %w", err)
	}
	return g, nil
}

// UpsertGame inserts or updates a game row keyed on espn_game_id.
// On insert, included_in_picks defaults to FALSE for Tue/Wed/Thu/Fri games (DOW 2/3/4/5), TRUE otherwise.
// On update, included_in_picks is left alone to preserve admin overrides.
func UpsertGame(ctx context.Context, pool *pgxpool.Pool, g *models.Game) (*models.Game, error) {
	result := &models.Game{}
	err := scanGame(pool.QueryRow(ctx, `
		INSERT INTO games (week_id, espn_game_id, home_team, away_team, home_team_name, away_team_name,
		                   home_team_record, away_team_record,
		                   spread, kickoff_at, home_score, away_score, winner, period, display_clock,
		                   status, included_in_picks)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16,
		        EXTRACT(DOW FROM $10 AT TIME ZONE 'America/New_York') NOT IN (2, 3, 4, 5))
		ON CONFLICT (espn_game_id) DO UPDATE SET
		    home_team        = EXCLUDED.home_team,
		    away_team        = EXCLUDED.away_team,
		    home_team_name   = EXCLUDED.home_team_name,
		    away_team_name   = EXCLUDED.away_team_name,
		    home_team_record = COALESCE(EXCLUDED.home_team_record, games.home_team_record),
		    away_team_record = COALESCE(EXCLUDED.away_team_record, games.away_team_record),
		    spread           = COALESCE(EXCLUDED.spread, games.spread),
		    kickoff_at       = EXCLUDED.kickoff_at,
		    home_score       = EXCLUDED.home_score,
		    away_score       = EXCLUDED.away_score,
		    winner           = EXCLUDED.winner,
		    period           = EXCLUDED.period,
		    display_clock    = EXCLUDED.display_clock,
		    status           = EXCLUDED.status,
		    updated_at       = NOW()
		WHERE (games.home_team, games.away_team, games.home_team_name, games.away_team_name,
		       games.home_team_record, games.away_team_record, games.spread, games.kickoff_at,
		       games.home_score, games.away_score, games.winner, games.period, games.display_clock, games.status)
		      IS DISTINCT FROM
		      (EXCLUDED.home_team, EXCLUDED.away_team, EXCLUDED.home_team_name, EXCLUDED.away_team_name,
		       COALESCE(EXCLUDED.home_team_record, games.home_team_record), COALESCE(EXCLUDED.away_team_record, games.away_team_record),
		       COALESCE(EXCLUDED.spread, games.spread), EXCLUDED.kickoff_at,
		       EXCLUDED.home_score, EXCLUDED.away_score, EXCLUDED.winner, EXCLUDED.period, EXCLUDED.display_clock, EXCLUDED.status)
		RETURNING `+gameColumns,
		g.WeekID, g.ESPNGameID, g.HomeTeam, g.AwayTeam, g.HomeTeamName, g.AwayTeamName,
		g.HomeTeamRecord, g.AwayTeamRecord,
		g.Spread, g.KickoffAt, g.HomeScore, g.AwayScore, g.Winner, g.Period, g.DisplayClock, g.Status,
	), result)
	if err != nil {
		// The WHERE clause above makes the DO UPDATE a no-op (and RETURNING
		// yield nothing) when ESPN sent back identical data — the common case
		// while polling a game that hasn't changed since the last sync. That's
		// not a failure, just nothing to report; fetch the existing row instead
		// of rewriting it and repaying a disk write for no reason.
		if errors.Is(err, pgx.ErrNoRows) {
			return GetGameByESPNID(ctx, pool, g.ESPNGameID)
		}
		return nil, fmt.Errorf("upsert game: %w", err)
	}
	return result, nil
}

func GetGameByESPNID(ctx context.Context, pool *pgxpool.Pool, espnGameID string) (*models.Game, error) {
	g := &models.Game{}
	err := scanGame(pool.QueryRow(ctx, `
		SELECT `+gameColumns+`
		FROM games WHERE espn_game_id = $1
	`, espnGameID), g)
	if err != nil {
		return nil, fmt.Errorf("get game by espn id: %w", err)
	}
	return g, nil
}

func SetGameIncluded(ctx context.Context, pool *pgxpool.Pool, gameID uuid.UUID, included bool) (*models.Game, error) {
	result := &models.Game{}
	err := scanGame(pool.QueryRow(ctx, `
		UPDATE games SET included_in_picks = $2, updated_at = NOW()
		WHERE id = $1
		RETURNING `+gameColumns,
		gameID, included,
	), result)
	if err != nil {
		return nil, fmt.Errorf("set game included: %w", err)
	}
	return result, nil
}

// ScorePicks re-scores all picks for final games — idempotent, safe to re-run.
// Skips games an admin has excluded from picks, so an excluded game's picks
// never get scored in the first place, rather than relying on every reader
// downstream to filter them back out. Only rows whose result would actually
// change get written, so calling this on every sync costs a read, not a
// rewrite of every already-scored pick.
func ScorePicks(ctx context.Context, pool *pgxpool.Pool) error {
	_, err := pool.Exec(ctx, `
		UPDATE picks
		SET is_correct = (picks.picked_team = games.winner),
		    updated_at = NOW()
		FROM games
		WHERE picks.game_id = games.id
		  AND games.status = 'final'
		  AND games.winner IS NOT NULL
		  AND games.included_in_picks = TRUE
		  AND picks.is_correct IS DISTINCT FROM (picks.picked_team = games.winner)
	`)
	if err != nil {
		return fmt.Errorf("score picks: %w", err)
	}
	return nil
}

// GetFrozenRecords returns the cached "season records" text for a week, if
// it's been computed before — nil if not yet cached.
func GetFrozenRecords(ctx context.Context, pool *pgxpool.Pool, weekID int) (*string, error) {
	var text *string
	if err := pool.QueryRow(ctx, `SELECT frozen_records FROM weeks WHERE id = $1`, weekID).Scan(&text); err != nil {
		return nil, fmt.Errorf("get frozen records: %w", err)
	}
	return text, nil
}

// SetFrozenRecords stores the computed "season records" text for a week, so
// future reads skip recomputing the floor-scoring standings query entirely.
func SetFrozenRecords(ctx context.Context, pool *pgxpool.Pool, weekID int, text string) error {
	if _, err := pool.Exec(ctx, `UPDATE weeks SET frozen_records = $2 WHERE id = $1`, weekID, text); err != nil {
		return fmt.Errorf("set frozen records: %w", err)
	}
	return nil
}

func GetWeekByID(ctx context.Context, pool *pgxpool.Pool, id int) (*models.Week, error) {
	w := &models.Week{}
	err := pool.QueryRow(ctx, `
		SELECT w.id, w.season_id, s.year, w.week_number, w.picks_lock_at, w.skip_auto_announce
		FROM weeks w
		JOIN seasons s ON w.season_id = s.id
		WHERE w.id = $1
	`, id).Scan(&w.ID, &w.SeasonID, &w.SeasonYear, &w.WeekNumber, &w.PicksLockAt, &w.SkipAutoAnnounce)
	if err != nil {
		return nil, fmt.Errorf("get week by id: %w", err)
	}
	return w, nil
}

func GetWeekByNumberAndSeason(ctx context.Context, pool *pgxpool.Pool, weekNumber, seasonYear int) (*models.Week, error) {
	w := &models.Week{}
	err := pool.QueryRow(ctx, `
		SELECT w.id, w.season_id, s.year, w.week_number, w.picks_lock_at, w.skip_auto_announce
		FROM weeks w
		JOIN seasons s ON w.season_id = s.id
		WHERE w.week_number = $1 AND s.year = $2
	`, weekNumber, seasonYear).Scan(&w.ID, &w.SeasonID, &w.SeasonYear, &w.WeekNumber, &w.PicksLockAt, &w.SkipAutoAnnounce)
	if err != nil {
		return nil, fmt.Errorf("get week by number and season: %w", err)
	}
	return w, nil
}

// SetWeekSkipAnnounce toggles whether the scheduler's automatic Saturday
// 1pm ET announcement should be skipped for this week.
func SetWeekSkipAnnounce(ctx context.Context, pool *pgxpool.Pool, weekID int, skip bool) (*models.Week, error) {
	var id int
	if err := pool.QueryRow(ctx, `
		UPDATE weeks SET skip_auto_announce = $2 WHERE id = $1 RETURNING id
	`, weekID, skip).Scan(&id); err != nil {
		return nil, fmt.Errorf("set week skip announce: %w", err)
	}
	return GetWeekByID(ctx, pool, id)
}

// ListSeasons returns all seasons, most recent year first.
func ListSeasons(ctx context.Context, pool *pgxpool.Pool) ([]models.Season, error) {
	rows, err := pool.Query(ctx, `
		SELECT id, year, is_active, created_at FROM seasons ORDER BY year DESC
	`)
	if err != nil {
		return nil, fmt.Errorf("list seasons: %w", err)
	}
	defer rows.Close()

	var seasons []models.Season
	for rows.Next() {
		var s models.Season
		if err := rows.Scan(&s.ID, &s.Year, &s.IsActive, &s.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan season: %w", err)
		}
		seasons = append(seasons, s)
	}
	return seasons, rows.Err()
}

// ListWeeksBySeason returns a season's weeks in order, for a week-picker UI.
func ListWeeksBySeason(ctx context.Context, pool *pgxpool.Pool, seasonYear int) ([]models.Week, error) {
	rows, err := pool.Query(ctx, `
		SELECT w.id, w.season_id, s.year, w.week_number, w.picks_lock_at
		FROM weeks w
		JOIN seasons s ON w.season_id = s.id
		WHERE s.year = $1
		ORDER BY w.week_number ASC
	`, seasonYear)
	if err != nil {
		return nil, fmt.Errorf("list weeks by season: %w", err)
	}
	defer rows.Close()

	var weeks []models.Week
	for rows.Next() {
		var w models.Week
		if err := rows.Scan(&w.ID, &w.SeasonID, &w.SeasonYear, &w.WeekNumber, &w.PicksLockAt); err != nil {
			return nil, fmt.Errorf("scan week: %w", err)
		}
		weeks = append(weeks, w)
	}
	return weeks, rows.Err()
}

func GetActiveWeek(ctx context.Context, pool *pgxpool.Pool) (*models.Week, error) {
	w := &models.Week{}
	err := pool.QueryRow(ctx, `
		SELECT w.id, w.season_id, s.year, w.week_number, w.picks_lock_at
		FROM weeks w
		JOIN seasons s ON w.season_id = s.id
		WHERE s.is_active = TRUE
		ORDER BY
		    CASE WHEN w.picks_lock_at >= NOW() THEN 0 ELSE 1 END,
		    CASE WHEN w.picks_lock_at >= NOW() THEN w.picks_lock_at END ASC NULLS LAST,
		    w.week_number DESC
		LIMIT 1
	`).Scan(&w.ID, &w.SeasonID, &w.SeasonYear, &w.WeekNumber, &w.PicksLockAt)
	if err != nil {
		return nil, fmt.Errorf("get active week: %w", err)
	}
	return w, nil
}
