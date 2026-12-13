import { useEffect, useRef, useState } from 'react'
import { getActiveWeek, getGames } from '../api/client'
import { usePicksStore } from '../stores/picksStore'
import GameCard from '../components/GameCard'
import type { Game, Week } from '../types'
import { groupByDay } from '../utils/groupByDay'

// Mirrors the backend's pickGraceMinutes (internal/db/queries/picks.go) —
// keep in sync so the UI's locked state matches what the API will actually accept.
const PICK_GRACE_MS = 15 * 60 * 1000

function isLocked(game: Game): boolean {
  return Date.now() > new Date(game.kickoff_at).getTime() + PICK_GRACE_MS
}

function sectionLabel(day: string, games: Game[]): string {
  const date = new Date(games[0].kickoff_at).toLocaleDateString('en-US', {
    month: 'long',
    day: 'numeric',
    timeZone: 'America/New_York',
  })
  return `${day}, ${date}`
}

export default function Picks() {
  const { picksByGameId, loadPicks, submitPicks, submitError } = usePicksStore()
  const [week, setWeek] = useState<Week | null>(null)
  const [games, setGames] = useState<Game[]>([])
  const [gamesLoading, setGamesLoading] = useState(true)
  const [error, setError] = useState('')
  const [draft, setDraft] = useState<Record<string, 'home' | 'away'>>({})
  const [submitting, setSubmitting] = useState(false)
  const [submitted, setSubmitted] = useState(false)
  const [editing, setEditing] = useState(false)
  const hydratedRef = useRef(false)

  useEffect(() => {
    const load = async () => {
      try {
        const weekRes = await getActiveWeek()
        const activeWeek = weekRes.data
        setWeek(activeWeek)

        await Promise.all([
          getGames(activeWeek.week_number, activeWeek.season_year).then((r) => setGames(r.data)),
          loadPicks(activeWeek.week_number, activeWeek.season_year),
        ])
      } catch {
        setError('Could not load games. Try refreshing.')
      } finally {
        setGamesLoading(false)
      }
    }
    load()
  }, [])

  // Initialize draft from saved picks exactly once, on first load. After
  // that, `draft` is owned entirely by user selections/submits — re-running
  // this on every picksByGameId change (e.g. a partial-failure submit only
  // merging in the picks that succeeded) would silently erase the selection
  // for whichever pick just failed to save.
  useEffect(() => {
    if (hydratedRef.current) return
    if (gamesLoading) return
    hydratedRef.current = true

    const initial: Record<string, 'home' | 'away'> = {}
    for (const [gameId, pick] of Object.entries(picksByGameId)) {
      initial[gameId] = pick.picked_team as 'home' | 'away'
    }
    setDraft(initial)
    // If they already have picks saved, start in submitted view
    if (Object.keys(picksByGameId).length > 0) {
      setSubmitted(true)
    }
  }, [picksByGameId, gamesLoading])

  const handleSelect = (gameId: string, team: 'home' | 'away') => {
    setDraft((prev) => ({ ...prev, [gameId]: team }))
  }

  // Fills every still-open game with whichever side the spread favors —
  // games that already locked are left untouched (can't be changed), and
  // pick'em games with no clear favorite (spread 0 or missing) are skipped.
  const handlePickFavorites = () => {
    setDraft((prev) => {
      const next = { ...prev }
      for (const game of games) {
        const locked = isLocked(game)
        if (locked) continue
        if (game.spread == null || game.spread === 0) continue
        next[game.id] = game.spread < 0 ? 'home' : 'away'
      }
      return next
    })
  }

  const handleSubmit = async () => {
    // Only resend picks that actually changed — otherwise re-submitting mid-
    // week re-sends every already-saved pick too, including ones for games
    // that have since locked, which the backend correctly (but confusingly)
    // rejects even though the user never touched them.
    const changed = Object.entries(draft).filter(
      ([gameId, team]) => picksByGameId[gameId]?.picked_team !== team
    )
    if (changed.length === 0) {
      setSubmitted(true)
      setEditing(false)
      return
    }

    setSubmitting(true)
    try {
      const picks = changed.map(([gameId, team]) => ({ gameId, team }))
      const allSaved = await submitPicks(picks)
      if (allSaved) {
        setSubmitted(true)
        setEditing(false)
      }
    } finally {
      setSubmitting(false)
    }
  }

  if (gamesLoading) {
    return (
      <div className="flex justify-center items-center h-64">
        <div className="w-8 h-8 border-4 border-indigo-500 border-t-transparent rounded-full animate-spin" />
      </div>
    )
  }

  if (error) {
    return <div className="text-center py-16 text-red-500">{error}</div>
  }

  if (games.length === 0) {
    return <div className="text-center py-16 text-gray-400">No games scheduled this week.</div>
  }

  // Submitted confirmation screen
  if (submitted && !editing) {
    const pickedCount = Object.keys(draft).length
    // Only games that haven't kicked off yet are actually actionable — a
    // missed game that already locked can't be picked anymore, so it
    // shouldn't be presented as something the user still needs to do.
    const openGames = games.filter((g) => !isLocked(g))
    const lockedGames = games.filter((g) => isLocked(g))
    const openMissing = openGames.filter((g) => !draft[g.id]).length
    const lockedMissed = lockedGames.filter((g) => !draft[g.id]).length
    const complete = openMissing === 0

    return (
      <div className="max-w-lg mx-auto px-4 py-6 space-y-6">
        <div className="flex flex-col items-center text-center space-y-6 py-10">
          <div
            className={`w-20 h-20 rounded-full flex items-center justify-center ${
              complete ? 'bg-green-100' : 'bg-amber-100'
            }`}
          >
            {complete ? (
              <svg className="w-10 h-10 text-green-600" fill="none" viewBox="0 0 24 24" stroke="currentColor" strokeWidth={2.5}>
                <path strokeLinecap="round" strokeLinejoin="round" d="M5 13l4 4L19 7" />
              </svg>
            ) : (
              <svg className="w-10 h-10 text-amber-600" fill="none" viewBox="0 0 24 24" stroke="currentColor" strokeWidth={2.5}>
                <path strokeLinecap="round" strokeLinejoin="round" d="M12 9v4m0 4h.01M10.29 3.86 1.82 18a2 2 0 0 0 1.71 3h16.94a2 2 0 0 0 1.71-3L13.71 3.86a2 2 0 0 0-3.42 0Z" />
              </svg>
            )}
          </div>
          <div className="space-y-2">
            <h2 className="text-2xl font-bold text-gray-900">
              {complete ? 'Picks Submitted!' : 'Picks Partially Submitted'}
            </h2>
            <p className="text-gray-500">
              Week {week?.week_number} — {pickedCount} of {games.length} games picked
            </p>
            {openMissing > 0 && (
              <p className="text-sm text-amber-600">
                {openMissing} game{openMissing === 1 ? '' : 's'} still {openMissing === 1 ? 'needs' : 'need'} a pick.
              </p>
            )}
            {lockedMissed > 0 && (
              <p className="text-sm text-gray-400">
                {lockedMissed} game{lockedMissed === 1 ? '' : 's'} already kicked off before {lockedMissed === 1 ? 'it was' : 'they were'} picked —
                that{lockedMissed === 1 ? "'s" : "'ll each be"} automatically credited based on the lowest score anyone else got that window, so it won't hurt your total.
              </p>
            )}
          </div>
          <button
            onClick={() => setEditing(true)}
            className="px-6 py-2.5 rounded-xl border border-gray-300 text-gray-700 font-medium text-sm
                       hover:bg-gray-50 transition-colors"
          >
            Edit Picks
          </button>
        </div>
      </div>
    )
  }

  // Editing / draft screen
  const pickedCount = Object.keys(draft).length

  return (
    <div className="max-w-lg mx-auto px-4 py-6 space-y-4">
      <div className="flex items-center justify-between">
        <h2 className="text-xl font-bold text-gray-900">Week {week?.week_number} Picks</h2>
        <span className="text-sm text-gray-500">{pickedCount}/{games.length} picked</span>
      </div>
      <button
        onClick={handlePickFavorites}
        className="text-sm font-medium px-3 py-1.5 rounded-lg border border-gray-300 text-gray-700
                   hover:bg-gray-50 transition-colors"
      >
        Pick All Favorites
      </button>
      {submitError && (
        <div className="rounded-lg bg-red-50 border border-red-200 px-3 py-2 text-sm text-red-700">
          {submitError}
        </div>
      )}

      <div className="space-y-5">
        {groupByDay(games).map(([day, dayGames]) => (
          <div key={day}>
            <p className="text-xs font-semibold text-gray-400 uppercase tracking-wide mb-2">
              {sectionLabel(day, dayGames)}
            </p>
            <div className="space-y-3">
              {dayGames.map((game) => (
                <GameCard
                  key={game.id}
                  game={game}
                  selected={draft[game.id] ?? null}
                  locked={isLocked(game)}
                  onSelect={handleSelect}
                />
              ))}
            </div>
          </div>
        ))}
      </div>

      <div className="pt-2">
        <button
          onClick={handleSubmit}
          disabled={submitting || pickedCount === 0}
          className="w-full py-3 rounded-xl bg-indigo-600 text-white font-semibold text-sm
                     hover:bg-indigo-700 disabled:opacity-50 disabled:cursor-not-allowed transition-colors"
        >
          {submitting ? 'Submitting…' : 'Submit Picks'}
        </button>
      </div>
    </div>
  )
}
