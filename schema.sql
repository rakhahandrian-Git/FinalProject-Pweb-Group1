CREATE DATABASE IF NOT EXISTS db_padel
CHARACTER SET utf8mb4
COLLATE utf8mb4_unicode_ci;

USE db_padel;

CREATE TABLE IF NOT EXISTS users (
    id INT AUTO_INCREMENT PRIMARY KEY,
    username VARCHAR(100) NOT NULL UNIQUE,
    email VARCHAR(150) NOT NULL UNIQUE,
    password_hash VARCHAR(255) NOT NULL,
    role ENUM('admin', 'player') NOT NULL DEFAULT 'player'
);

CREATE TABLE IF NOT EXISTS courts (
    id INT AUTO_INCREMENT PRIMARY KEY,
    name VARCHAR(100) NOT NULL UNIQUE,
    type ENUM('indoor', 'outdoor') NOT NULL,
    price_per_hour DECIMAL(10,2) NOT NULL,
    is_active BOOLEAN NOT NULL DEFAULT TRUE
);

CREATE TABLE IF NOT EXISTS bookings (
    id INT AUTO_INCREMENT PRIMARY KEY,
    user_id INT NOT NULL,
    court_id INT NOT NULL,
    booking_date DATE NOT NULL,
    start_time TIME NOT NULL,
    end_time TIME NOT NULL,
    total_price DECIMAL(10,2) NOT NULL,
    status ENUM('confirmed', 'cancelled') NOT NULL DEFAULT 'confirmed',
    FOREIGN KEY (user_id) REFERENCES users(id),
    FOREIGN KEY (court_id) REFERENCES courts(id)
);

CREATE TABLE IF NOT EXISTS equipment (
    id INT AUTO_INCREMENT PRIMARY KEY,
    name VARCHAR(100) NOT NULL UNIQUE, -- Prevent duplicate equipment names
    description TEXT,
    stock INT NOT NULL DEFAULT 0,
    rental_price DECIMAL(10,2) NOT NULL
);

CREATE TABLE IF NOT EXISTS rentals (
    id INT AUTO_INCREMENT PRIMARY KEY,
    user_id INT NOT NULL,
    equipment_id INT NOT NULL,
    quantity INT NOT NULL,
    rental_date DATE NOT NULL,
    due_date DATE NOT NULL, -- change from "return_date" to "due_date" (Scheduled return date)
    actual_return_date DATE DEFAULT NULL, -- NEW (Actual return date)
    total_price DECIMAL(10,2) NOT NULL,
    status ENUM('reserved', 'rented', 'returned', 'cancelled')
        NOT NULL DEFAULT 'reserved',
    FOREIGN KEY (user_id) REFERENCES users(id),
    FOREIGN KEY (equipment_id) REFERENCES equipment(id)
);

CREATE TABLE IF NOT EXISTS membership_plans (
    id INT AUTO_INCREMENT PRIMARY KEY,
    name VARCHAR(100) NOT NULL UNIQUE,
    duration_months INT NOT NULL,
    price DECIMAL(10,2) NOT NULL,
    discount_percent DECIMAL(5,2) NOT NULL DEFAULT 0 -- RENAMED (Discount Percentage)
);

CREATE TABLE IF NOT EXISTS memberships (
    id INT AUTO_INCREMENT PRIMARY KEY,
    user_id INT NOT NULL,
    plan_id INT NOT NULL,
    start_date DATE NOT NULL,
    end_date DATE NOT NULL,
    purchase_price DECIMAL(10,2) NOT NULL, -- NEW (Price at purchase)
    FOREIGN KEY (user_id) REFERENCES users(id),
    FOREIGN KEY (plan_id) REFERENCES membership_plans(id)
);

-- test data for development purposes

-- sample courts
INSERT IGNORE INTO courts (name, type, price_per_hour, is_active)
VALUES
    ('Court 1', 'indoor', 30.00, TRUE),
    ('Court 2', 'indoor', 30.00, TRUE),
    ('Court 3', 'outdoor', 25.00, TRUE),
    ('Court 4', 'outdoor', 25.00, TRUE);

-- sample equipment
    INSERT IGNORE INTO equipment (name, description, stock, rental_price) -- Adding IGNORE
VALUES
    ('Padel Racket', 'Standard padel racket', 20, 5.00),
    ('Padel Balls', 'Set of three padel balls', 30, 2.00),
    ('Premium Racket', 'Professional padel racket', 10, 8.00);

-- Sample membership plans
    INSERT IGNORE INTO membership_plans (name, duration_months, price, discount_percent)
VALUES
    ('Basic', 1, 20.00, 5.00),
    ('Standard', 3, 50.00, 10.00),
    ('Premium', 12, 150.00, 20.00);
