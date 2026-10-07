CREATE TABLE probe_items (
    id      bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    label   text NOT NULL
);