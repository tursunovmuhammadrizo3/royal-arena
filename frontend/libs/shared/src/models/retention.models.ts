export interface ActivityTicker {
  id: number;
  source: 'match' | 'poker' | string;
  game_code: string;
  game_name: string;
  username: string;
  payout_amount: string;
  finished_at: string;
}

export interface LeaderboardEntry {
  rank: number;
  user_id: number;
  username: string;
  display_name: string;
  elo_rating: number;
  matches_played: number;
  wins: number;
  net_profit: string;
}

export interface LeaderboardResponse {
  period: 'weekly' | 'monthly';
  period_start: string;
  entries: LeaderboardEntry[];
  my_rank: LeaderboardEntry | null;
}

export interface DailyQuest {
  id: number;
  quest_code: string;
  title: string;
  progress: number;
  target: number;
  reward_ton: string;
  completed: boolean;
  claimed: boolean;
}

export interface DailyQuestsResponse {
  date: string;
  items: DailyQuest[];
}
