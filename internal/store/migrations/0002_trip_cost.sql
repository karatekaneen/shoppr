-- What a finished trip cost, in öre (1/100 SEK). NULL when not entered.
ALTER TABLE trips ADD COLUMN cost INTEGER CHECK (cost IS NULL OR cost >= 0);
