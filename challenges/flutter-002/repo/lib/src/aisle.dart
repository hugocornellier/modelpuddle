/// Store sections, in the order a walk through the shop meets them.
enum Aisle {
  produce('Produce'),
  bakery('Bakery'),
  dairy('Dairy & eggs'),
  meat('Meat & fish'),
  pantry('Pantry'),
  frozen('Frozen'),
  household('Household'),
  other('Other');

  const Aisle(this.label);

  final String label;
}

// Phrases are checked before single words, so "ice cream" is frozen
// rather than dairy.
const _phrases = <String, Aisle>{
  'ice cream': Aisle.frozen,
  'frozen peas': Aisle.frozen,
  'fish fingers': Aisle.frozen,
  'peanut butter': Aisle.pantry,
  'olive oil': Aisle.pantry,
  'bin bags': Aisle.household,
  'kitchen roll': Aisle.household,
  'washing up liquid': Aisle.household,
};

const _words = <String, Aisle>{
  'apple': Aisle.produce,
  'banana': Aisle.produce,
  'carrot': Aisle.produce,
  'grape': Aisle.produce,
  'lemon': Aisle.produce,
  'lettuce': Aisle.produce,
  'onion': Aisle.produce,
  'pear': Aisle.produce,
  'potato': Aisle.produce,
  'spinach': Aisle.produce,
  'tomato': Aisle.produce,
  'bagel': Aisle.bakery,
  'baguette': Aisle.bakery,
  'bread': Aisle.bakery,
  'bun': Aisle.bakery,
  'croissant': Aisle.bakery,
  'loaf': Aisle.bakery,
  'butter': Aisle.dairy,
  'cheese': Aisle.dairy,
  'cream': Aisle.dairy,
  'egg': Aisle.dairy,
  'milk': Aisle.dairy,
  'yogurt': Aisle.dairy,
  'yoghurt': Aisle.dairy,
  'bacon': Aisle.meat,
  'beef': Aisle.meat,
  'chicken': Aisle.meat,
  'ham': Aisle.meat,
  'mince': Aisle.meat,
  'salmon': Aisle.meat,
  'sausage': Aisle.meat,
  'tuna': Aisle.meat,
  'bean': Aisle.pantry,
  'cereal': Aisle.pantry,
  'coffee': Aisle.pantry,
  'flour': Aisle.pantry,
  'honey': Aisle.pantry,
  'jam': Aisle.pantry,
  'oat': Aisle.pantry,
  'pasta': Aisle.pantry,
  'rice': Aisle.pantry,
  'salt': Aisle.pantry,
  'sugar': Aisle.pantry,
  'tea': Aisle.pantry,
  'fries': Aisle.frozen,
  'pizza': Aisle.frozen,
  'detergent': Aisle.household,
  'foil': Aisle.household,
  'soap': Aisle.household,
  'sponge': Aisle.household,
  'tissue': Aisle.household,
};

/// Best guess at where [name] is shelved, from the words in it.
Aisle guessAisle(String name) {
  final lower = name.toLowerCase();
  for (final entry in _phrases.entries) {
    if (lower.contains(entry.key)) return entry.value;
  }
  for (final word in lower.split(RegExp('[^a-z]+'))) {
    if (word.isEmpty) continue;
    final aisle = _words[word] ?? _words[_singular(word)];
    if (aisle != null) return aisle;
  }
  return Aisle.other;
}

// Rough English singular: "tomatoes" -> "tomato", "eggs" -> "egg".
// Words ending in "ss" ("cress") are left alone.
String _singular(String word) {
  if (word.length > 4 && word.endsWith('oes')) {
    return word.substring(0, word.length - 2);
  }
  if (word.length > 3 && word.endsWith('s') && !word.endsWith('ss')) {
    return word.substring(0, word.length - 1);
  }
  return word;
}
