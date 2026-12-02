<!-- status: draft -->
# Area guide: profile

- A profile value is set by its key with profile.set_value. The keys are in the outline, before each label.
- Send a number without its unit ("612", not "612 m2").
- The accommodation schedule: read accommodation shows its lines with ids. Lines the building type or the documents give are already there, often with blank levels and areas; to fill several lines, levels and areas together, send one profile.fill_rooms with every space in its rooms list (existing lines by id, missing spaces by name). Use profile.accommodation set for one field on some lines, and profile.add_room for one new space.
- A value the PM sets is theirs and outranks what documents say. "Clear my value" or "go back to the documents" is reset true.
