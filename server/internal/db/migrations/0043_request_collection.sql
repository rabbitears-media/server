-- The TMDB franchise collection a requested movie belongs to, as TMDB named
-- it when the request was made; both absent for a show or a movie in none.
ALTER TABLE media_request ADD COLUMN collection_tmdb_id INTEGER;
ALTER TABLE media_request ADD COLUMN collection_name TEXT;
