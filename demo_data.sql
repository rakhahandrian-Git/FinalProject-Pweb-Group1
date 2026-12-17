USE db_padel;

-- ==========================================
-- DEMO ACCOUNTS
-- ==========================================

-- Administrator
INSERT IGNORE INTO users
    (username, email, password_hash, role)
VALUES
    ('demo_admin',
     'demo_admin@padel.example',
     '$2a$10$BqY8f9fx3fXlhTKyBbM9g.1AFf2Nq0CgZgwnXnOm.ZKgObXQXBUX6',
     'admin');

-- Players
INSERT IGNORE INTO users
    (username, email, password_hash, role)
VALUES
    ('demo_player1',
     'demo_player1@padel.example',
     '$2a$10$Rs7GIs0k/qV5mMlYY1Uutup1ORtqitXXdJJA.PeUjsyYu0RypET0y',
     'player'),

    ('demo_player2',
     'demo_player2@padel.example',
     '$2a$10$Rs7GIs0k/qV5mMlYY1Uutup1ORtqitXXdJJA.PeUjsyYu0RypET0y',
     'player');


-- ==========================================
-- ACTIVE PREMIUM MEMBERSHIP
-- ==========================================

INSERT INTO memberships
    (user_id, plan_id, start_date, end_date, purchase_price)
SELECT
    u.id,
    p.id,
    CURDATE(),
    DATE_ADD(CURDATE(), INTERVAL p.duration_months MONTH),
    p.price
FROM users u
CROSS JOIN membership_plans p
WHERE u.username = 'demo_player1'
AND u.email = 'demo_player1@padel.example'
AND u.role = 'player'
AND p.name = 'Premium'
AND NOT EXISTS (
    SELECT 1
    FROM memberships m
    WHERE m.user_id = u.id
);


-- ==========================================
-- EXPIRED BASIC MEMBERSHIP
-- ==========================================

INSERT INTO memberships
    (user_id, plan_id, start_date, end_date, purchase_price)
SELECT
    u.id,
    p.id,
    DATE_SUB(CURDATE(), INTERVAL 2 MONTH),
    DATE_SUB(CURDATE(), INTERVAL 1 MONTH),
    p.price
FROM users u
CROSS JOIN membership_plans p
WHERE u.username = 'demo_player2'
AND u.email = 'demo_player2@padel.example'
AND u.role = 'player'
AND p.name = 'Basic'
AND NOT EXISTS (
    SELECT 1
    FROM memberships m
    WHERE m.user_id = u.id
);