/** The job the planner opens with when nothing is saved yet. */
export const SAMPLE_JOB = `# Sample order: two bracket designs
units mm
material steel-s235
thickness 3

plate "Mounting bracket" x10
  outline rect 0 0 120 80 r6
  cut circle 20 20 d8
  cut circle 100 20 d8
  cut slot 30 60 90 60 w6
end

plate "Gusset" x4
  outline polygon 0,0 90,0 0,90
  cut circle 18 18 d10
  cut polygon 40,10 60,10 40,30
end
`;
