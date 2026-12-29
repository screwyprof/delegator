-- +migrate Up
-- The checkpoint becomes a block level. TzKT renumbers its ids from time to time, so an id is no
-- place to resume from; for the same reason a delegation is now identified by its block and its id
-- within it, or a renumbered id could collide with a stored one and drop a new delegation.
--
-- This empties the table and the scraper loads the whole history again (well under a minute), because
-- the stored rows can't be repaired in place: they include operations that failed on chain, copies
-- from blocks that were replaced, and copies made under renumbered ids. Until then the API returns
-- the part that is loaded so far.
TRUNCATE delegations;
DELETE FROM scraper_checkpoint;

ALTER TABLE scraper_checkpoint RENAME COLUMN last_id TO last_level;
ALTER TABLE delegations DROP CONSTRAINT delegations_pkey, ADD PRIMARY KEY (level, id);
