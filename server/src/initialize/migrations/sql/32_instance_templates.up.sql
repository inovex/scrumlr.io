-- Instance templates belong to no user: they have no creator and are maintained by administrators.
ALTER TABLE board_templates ALTER COLUMN creator DROP NOT NULL;

-- Seed the recommended templates as instance templates with fixed ids. Names and descriptions are
-- translation keys that the client translates as long as an administrator has not edited them.
-- The creation time is staggered so that the recommended order is kept when sorting by created_at.
INSERT INTO board_templates (id, creator, "name", description, "favourite", created_at, modified_at) VALUES
  ('7e3a1000-0000-4000-8000-000000000001', NULL, 'template.lean_coffee.name', 'template.lean_coffee.description', false, now() + interval '1 milliseconds', now() + interval '1 milliseconds'),
  ('7e3a1000-0000-4000-8000-000000000002', NULL, 'template.quick_review.name', 'template.quick_review.description', false, now() + interval '2 milliseconds', now() + interval '2 milliseconds'),
  ('7e3a1000-0000-4000-8000-000000000003', NULL, 'template.status_quo_check.name', 'template.status_quo_check.description', false, now() + interval '3 milliseconds', now() + interval '3 milliseconds'),
  ('7e3a1000-0000-4000-8000-000000000004', NULL, 'template.mood.name', 'template.mood.description', false, now() + interval '4 milliseconds', now() + interval '4 milliseconds'),
  ('7e3a1000-0000-4000-8000-000000000005', NULL, 'template.kalm.name', 'template.kalm.description', false, now() + interval '5 milliseconds', now() + interval '5 milliseconds'),
  ('7e3a1000-0000-4000-8000-000000000006', NULL, 'template.4l.name', 'template.4l.description', false, now() + interval '6 milliseconds', now() + interval '6 milliseconds'),
  ('7e3a1000-0000-4000-8000-000000000007', NULL, 'template.swot.name', 'template.swot.description', false, now() + interval '7 milliseconds', now() + interval '7 milliseconds')
ON CONFLICT (id) DO NOTHING;

INSERT INTO column_templates (id, "board_template", name, description, color, "visible", "index") VALUES
  ('7e3a2000-0000-4000-8000-000001000000', '7e3a1000-0000-4000-8000-000000000001', 'template.lean_coffee.column.lean_coffee.name', 'template.lean_coffee.column.lean_coffee.description', 'backlog-blue', true, 0),
  ('7e3a2000-0000-4000-8000-000001000001', '7e3a1000-0000-4000-8000-000000000001', 'template.lean_coffee.column.actions.name', 'template.lean_coffee.column.actions.description', 'planning-pink', false, 1),
  ('7e3a2000-0000-4000-8000-000002000000', '7e3a1000-0000-4000-8000-000000000002', 'template.quick_review.column.positive.name', 'template.quick_review.column.positive.description', 'backlog-blue', true, 0),
  ('7e3a2000-0000-4000-8000-000002000001', '7e3a1000-0000-4000-8000-000000000002', 'template.quick_review.column.negative.name', 'template.quick_review.column.negative.description', 'poker-purple', true, 1),
  ('7e3a2000-0000-4000-8000-000002000002', '7e3a1000-0000-4000-8000-000000000002', 'template.quick_review.column.actions.name', 'template.quick_review.column.actions.description', 'planning-pink', false, 2),
  ('7e3a2000-0000-4000-8000-000003000000', '7e3a1000-0000-4000-8000-000000000003', 'template.status_quo_check.column.start.name', 'template.status_quo_check.column.start.description', 'backlog-blue', true, 0),
  ('7e3a2000-0000-4000-8000-000003000001', '7e3a1000-0000-4000-8000-000000000003', 'template.status_quo_check.column.stop.name', 'template.status_quo_check.column.stop.description', 'goal-green', true, 1),
  ('7e3a2000-0000-4000-8000-000003000002', '7e3a1000-0000-4000-8000-000000000003', 'template.status_quo_check.column.continue.name', 'template.status_quo_check.column.continue.description', 'online-orange', true, 2),
  ('7e3a2000-0000-4000-8000-000003000003', '7e3a1000-0000-4000-8000-000000000003', 'template.status_quo_check.column.actions.name', 'template.status_quo_check.column.actions.description', 'planning-pink', false, 3),
  ('7e3a2000-0000-4000-8000-000004000000', '7e3a1000-0000-4000-8000-000000000004', 'template.mood.column.mad.name', 'template.mood.column.mad.description', 'backlog-blue', true, 0),
  ('7e3a2000-0000-4000-8000-000004000001', '7e3a1000-0000-4000-8000-000000000004', 'template.mood.column.sad.name', 'template.mood.column.sad.description', 'online-orange', true, 1),
  ('7e3a2000-0000-4000-8000-000004000002', '7e3a1000-0000-4000-8000-000000000004', 'template.mood.column.glad.name', 'template.mood.column.glad.description', 'poker-purple', true, 2),
  ('7e3a2000-0000-4000-8000-000004000003', '7e3a1000-0000-4000-8000-000000000004', 'template.mood.column.actions.name', 'template.mood.column.actions.description', 'planning-pink', false, 3),
  ('7e3a2000-0000-4000-8000-000005000000', '7e3a1000-0000-4000-8000-000000000005', 'template.kalm.column.keep.name', 'template.kalm.column.keep.description', 'backlog-blue', true, 0),
  ('7e3a2000-0000-4000-8000-000005000001', '7e3a1000-0000-4000-8000-000000000005', 'template.kalm.column.add.name', 'template.kalm.column.add.description', 'yielding-yellow', true, 1),
  ('7e3a2000-0000-4000-8000-000005000002', '7e3a1000-0000-4000-8000-000000000005', 'template.kalm.column.less.name', 'template.kalm.column.less.description', 'goal-green', true, 2),
  ('7e3a2000-0000-4000-8000-000005000003', '7e3a1000-0000-4000-8000-000000000005', 'template.kalm.column.more.name', 'template.kalm.column.more.description', 'poker-purple', true, 3),
  ('7e3a2000-0000-4000-8000-000005000004', '7e3a1000-0000-4000-8000-000000000005', 'template.kalm.column.actions.name', 'template.kalm.column.actions.description', 'planning-pink', false, 4),
  ('7e3a2000-0000-4000-8000-000006000000', '7e3a1000-0000-4000-8000-000000000006', 'template.4l.column.liked.name', 'template.4l.column.liked.description', 'backlog-blue', true, 0),
  ('7e3a2000-0000-4000-8000-000006000001', '7e3a1000-0000-4000-8000-000000000006', 'template.4l.column.learned.name', 'template.4l.column.learned.description', 'poker-purple', true, 1),
  ('7e3a2000-0000-4000-8000-000006000002', '7e3a1000-0000-4000-8000-000000000006', 'template.4l.column.lacked.name', 'template.4l.column.lacked.description', 'value-violet', true, 2),
  ('7e3a2000-0000-4000-8000-000006000003', '7e3a1000-0000-4000-8000-000000000006', 'template.4l.column.longed_for.name', 'template.4l.column.longed_for.description', 'planning-pink', true, 3),
  ('7e3a2000-0000-4000-8000-000006000004', '7e3a1000-0000-4000-8000-000000000006', 'template.4l.column.actions.name', 'template.4l.column.actions.description', 'planning-pink', false, 4),
  ('7e3a2000-0000-4000-8000-000007000000', '7e3a1000-0000-4000-8000-000000000007', 'template.swot.column.strengths.name', 'template.swot.column.strengths.description', 'backlog-blue', true, 0),
  ('7e3a2000-0000-4000-8000-000007000001', '7e3a1000-0000-4000-8000-000000000007', 'template.swot.column.weaknesses.name', 'template.swot.column.weaknesses.description', 'online-orange', true, 1),
  ('7e3a2000-0000-4000-8000-000007000002', '7e3a1000-0000-4000-8000-000000000007', 'template.swot.column.opportunities.name', 'template.swot.column.opportunities.description', 'goal-green', true, 2),
  ('7e3a2000-0000-4000-8000-000007000003', '7e3a1000-0000-4000-8000-000000000007', 'template.swot.column.threats.name', 'template.swot.column.threats.description', 'yielding-yellow', true, 3),
  ('7e3a2000-0000-4000-8000-000007000004', '7e3a1000-0000-4000-8000-000000000007', 'template.swot.column.actions.name', 'template.swot.column.actions.description', 'planning-pink', false, 4)
ON CONFLICT (id) DO NOTHING;
