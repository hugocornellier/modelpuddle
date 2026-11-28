-- Colours were the lowest free index in each family, so every family's first model was colour 0.
-- They now start at a hash of the model name (colourStart in model_badges.go); clearing the table
-- once has the server give every model its colour again under that rule, oldest first run first,
-- the next time it shows a board.
DELETE FROM model_colours;
